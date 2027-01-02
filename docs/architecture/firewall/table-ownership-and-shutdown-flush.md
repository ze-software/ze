# Firewall Table Ownership and Shutdown Flush

Producers across components and plugins register firewall tables or sets with
one shared registry: the firewall engine (including conntrack helpers and
sourced `policy address-group` lowering), copp,
policy-routes, ddos-local, firewall-irr, firewall-wireguard,
the FlowSpec bridge, the anomaly-shape responder, GTSM, the IKE tunnel-source
guard, and the VRRP accept, owner and backup filters (with `iface-rpf`
reserving its table name without registering tables). All of them run in
process. This document holds the rules that keep their tables verified,
visible, reconciled and removed, the traps a test plugin met while proving the
last one, and the one-time removal that clears what a build before Rule 2 was
enforced left in the kernel.

<!-- source: internal/component/firewall/registry.go -- ApplyTables, ApplyAll, applyPass, FlushAllTables -->
<!-- source: internal/component/firewall/backend.go -- LoadBackend, loadBackendLocked -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Static policy groups hold values without per-entry expiry. This applies when policy groups replace firewall table sets. | Adding a firewall-only timeout to a static member or silently converting a timed entry to permanent membership | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-12 |
| All firewall tables referencing a dynamic policy group share its learned addresses. | Learning a separate membership in each table or requiring a local insertion rule in a reader. | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-13 |
| Refresh the shared expiry of a learned address on each successful insertion. | Expiring a refreshed address at its original deadline or extending its lifetime on a read-only match. | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-13 |
| The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model. Chains sharing a dynamic group sit in one `inet` table. | Referencing the same `dynamic` group from two firewall tables or collapsing separate logical tables into one kernel table. | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-14 |
| Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via in-place chain and rule updates; flush and recreate a dynamic set only when its own `size` or `family` changes. | Wiping learned dynamic entries on an unrelated firewall reload or pretending Linux can resize a live `nf_tables` set in place. | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-14 |

## Shared learned membership

Under [decision 14](../../../plan/records/ruling-policy-address-group-everywhere.md#dynamic-group-linux-nf_tables-limits-and-reload-preservation-2026-12-14)
(narrowing [decision 11](../../../plan/records/ruling-policy-address-group-everywhere.md#shared-learned-membership-2026-12-13)
under the Linux `nf_tables` table-scoped set limit), a `dynamic` address group
may be referenced by at most one firewall table. Within that table, every chain
shares one kernel set: a packet added by an insertion chain is immediately
visible to any read-only match chain in the same table. Referencing the same
`dynamic` group from two firewall tables is refused at commit, with the fix to
place the sharing chains in one `inet` table.
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSet -->

## Sliding expiry

[Decision 12](../../../plan/records/ruling-policy-address-group-everywhere.md#sliding-expiry-2026-12-13)
and [decision 15](../../../plan/records/ruling-policy-address-group-everywhere.md#dynamic-group-linux-nf_tables-limits-and-reload-preservation-2026-12-14)
give each learned address one sliding deadline in its table's set. With a
60-second timeout, an insertion at second 0 and a second insertion at
second 50 keep the address live until second 110. A lookup at second 90
does not extend it. Unrelated firewall reloads update chains and rules in
place so learned entries keep their remaining timeouts; changing the group's
own `size` or `family` recreates and flushes the set.

The [packet experiment](#packet-learning-at-capacity) found that plain
`add` does not renew the timeout. The [dynamic group design](../../../plan/post-release/features/spec-firewall-dynamic-address-group.md#sliding-expiry)
therefore requires the backend to use `update` (`NFT_DYNSET_OP_UPDATE`) and
prove renewal before enabling learning.
<!-- source: plan/records/ruling-policy-address-group-everywhere.md -- decision 12 -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Empty named IPv4 and IPv6 interval sets matched no source packets on the Linux test server. | docs/architecture/firewall/table-ownership-and-shutdown-flush.md Empty interval sets | verified: ran the UDP probe below on Linux 7.3.0-ze, then repeated with both loopback addresses in the sets. | 2026-12-12 |
| On the Linux test server, a full dynamic set stops evaluation of the rule that tries to add a new key. A drop in that rule is skipped. A separate drop rule after the insertion in a dedicated chain still runs. Adding an existing key does not renew its timeout. | docs/architecture/firewall/table-ownership-and-shutdown-flush.md Packet learning at capacity | verified: ran the nft tool in an isolated network namespace on Linux 7.3.0-ze. A UDP input rule added the sender to a one-entry IPv4 set with a three-second timeout. Sent twice from 127.0.0.2 and once from 127.0.0.3. The original timer continued to decrease. With insertion and drop in one rule the listener received the third packet. With a jump to a chain containing the insertion followed by a separate drop rule, the drop counter reached three and the listener received nothing. | 2026-12-12 |
| Ze's nftables backend submits the desired table changes in one netlink batch. nftables commits that batch as one ruleset change. | internal/plugins/firewall/nft/backend_linux.go Apply, vendor/github.com/google/nftables/conn.go Flush and batch, https://github.com/torvalds/linux v6.12 net/netfilter/nf_tables_api.c nf_tables_commit | verified: backend, vendored client and kernel source | 2026-12-01 |
| At each apply the nftables backend updates tables carrying surviving dynamic (`SetFlagDynamic`) sets in place inside one atomic netlink batch through `Conn.FlushChain`. Tables that hold no dynamic sets keep whole-table replacement. | internal/plugins/firewall/nft/backend_linux.go Apply, internal/plugins/firewall/nft/backend_linux.go applyTableInPlace, internal/plugins/firewall/nft/restore_linux.go PrepareTableRestore, internal/plugins/firewall/nft/restore_linux.go stageNftRestoreBatchInPlace | verified: read the apply and restore functions and ran `TestDynamicRebuild` in an isolated Linux netns | 2026-12-15 |
| A named set element's configured `timeout` reaches the kernel as that element's timeout only when its set carries `flags-timeout`; on a `flags-interval` address set it rides the interval's start element. | internal/component/firewall/config.go parseSetElements, internal/plugins/firewall/nft/lower_linux.go lowerSet, test/firewall/firewall-set-element-timeout.ci | verified: read the parser and the lowering; the functional test lists the element with its timeout in the kernel | 2026-12-12 |
| Because each apply adds a set's elements again, a configured element timeout counts from the last firewall apply rather than from the commit that wrote it, and an element the kernel expired is programmed again at the next apply. | internal/plugins/firewall/nft/backend_linux.go Apply | verified: ran the configuration from `test/firewall/firewall-set-element-timeout.ci` with a 3-second timeout in an isolated Linux network namespace. After 4 seconds `nft list ruleset` showed only 10.0.0.2. Renamed the term and sent SIGHUP. The set again included 10.0.0.1 with 2.916 seconds left. | 2026-12-12 |
| `flags-dynamic` and `flags-constant` lower to the kernel set's dynamic and constant flags. Packet-learned dynamic groups add and refresh entries from the packet path via `lowerAddToGroup` (`expr.Dynset` with `NFT_DYNSET_OP_UPDATE`). Constant sets never change elements after table creation. | internal/plugins/firewall/nft/lower_linux.go lowerSet, internal/plugins/firewall/nft/lower_linux.go lowerAddToGroup | verified: read `lowerSet` and `lowerAddToGroup`, and ran `TestDynamicSlidingExpiry` in an isolated Linux netns | 2026-12-15 |
| Verify refuses `flags-constant` beside `flags-dynamic` or `flags-timeout`, and refuses an element timeout in a set without `flags-timeout`. | internal/component/firewall/model.go Set.validateFlags, internal/component/firewall/model.go Set.validateElements | verified: read both functions | 2026-12-12 |
| Only three match fields read a named set: an address match reads an `ipv4` or `ipv6` set, a port match an `inet-service` set, and an interface match an `ifname` set. No match reads a `mark` or `ether` set. | internal/component/firewall/validate.go validateSetFieldMatch, internal/component/firewall/explain.go | verified: read the pairing check, and the offline evaluator, which answers a `mark` or `ether` set as unevaluated | 2026-12-12 |
| The firewall already chooses the kernel set flags itself for the sets it builds: an address match holding more than one prefix is lowered to an anonymous set with the constant and interval flags, and the CoPP neighbor sets and the IRR sets carry the interval flag. | internal/plugins/firewall/nft/lower_linux.go lowerAddrListMatch, internal/plugins/copp/translate.go, internal/component/firewall/plugins/irr/sets.go | verified: read the three producers | 2026-12-12 |
| Negated set lookup (`NFT_LOOKUP_F_INV`) in Linux `nf_tables` matches every packet when the referenced set is empty, and `nf_tables` exposes no packet-path expression to check `set->nelems > 0` atomically. | vendor/github.com/google/nftables/expr/lookup.go Lookup, vendor/golang.org/x/sys/unix/ztypes_linux.go, plan/records/ruling-policy-address-group-everywhere.md | verified: read `expr.Lookup.marshalData` setting `unix.NFT_LOOKUP_F_INV` and confirmed with decision 13 | 2026-12-14 |
| Every `nf_tables` set belongs strictly to one table (`Set.Table`) and cannot be referenced by rules in another kernel table. | vendor/github.com/google/nftables/set.go Set, internal/plugins/firewall/nft/backend_linux.go applySet | verified: read `nftables.Set` requiring a single `Table` pointer and `applySet` binding sets to one table | 2026-12-14 |
| The vendored `google/nftables` client exposes `Set.Size`, `Set.Timeout`, `SetElement.Expires`, `Conn.FlushChain`, and `expr.Dynset` with `unix.NFT_DYNSET_OP_UPDATE` (there is no `expr.DynsetOpUpdate` constant). | vendor/github.com/google/nftables/set.go Set, vendor/github.com/google/nftables/chain.go FlushChain, vendor/github.com/google/nftables/expr/dynset.go Dynset, vendor/golang.org/x/sys/unix/ztypes_linux.go | verified: read all four vendored files and confirmed struct fields, `FlushChain`, and `unix.NFT_DYNSET_OP_UPDATE = 0x1` | 2026-12-14 |
| In Linux `nf_tables`, a set's maximum size (`set->size`) and key type are immutable after set creation; per-rule `expr.Dynset.Timeout` carries the timeout applied to future insertions and refreshes without deleting the set. | vendor/github.com/google/nftables/expr/dynset.go Dynset, internal/plugins/firewall/nft/dynamic_integration_linux_test.go TestDynamicRebuild, plan/records/ruling-policy-address-group-everywhere.md | verified: `TestDynamicRebuild` in a Linux netns proved `expr.Dynset.Timeout` applies edited timeouts while in-place reload preserves existing entries. `size` and `family` edits recreate and flush cleanly in one batch. | 2026-12-15 |
| Linux `nf_tables` enforces a maximum chain jump stack depth of 16 (`NFT_JUMP_STACK_SIZE = 16`) and rejects deeper nested jumps with `EMLINK`. | https://github.com/torvalds/linux v6.12 include/net/netfilter/nf_tables.h NFT_JUMP_STACK_SIZE, internal/plugins/firewall/nft/dynamic_integration_linux_test.go TestDynamicJumpDepthKernelLimit | verified: `TestDynamicJumpDepthKernelLimit` in a Linux netns proved `nft_chain_validate` permits 16 stack frames (base chain plus 15 jumps or gotos, including `_ze_dyn_` helpers). It rejects 17 frames with `EMLINK`. | 2026-12-15 |
| Vendored `google/nftables/expr/tproxy.go` `marshalData` emits 4-byte big-endian `NFTA_TPROXY_FAMILY` and unconditionally emits `NFTA_TPROXY_REG_PORT` even when `RegPort == 0`, while `unmarshal` reads `NFTA_TPROXY_FAMILY` with `ad.Uint8()` (failing on a 4-byte attribute) and `NFTA_TPROXY_REG_PORT`/`NFTA_TPROXY_REG_ADDR` with `ad.Uint32()`. | vendor/github.com/google/nftables/expr/tproxy.go marshalData, vendor/github.com/google/nftables/expr/tproxy.go unmarshal | verified: read `marshalData` and `unmarshal` in `vendor/github.com/google/nftables/expr/tproxy.go` | 2026-12-18 |
| Vendored `google/nftables/set.go` `Conn.AddSet` emits a first `NFTA_SET_DESC` attribute when `Set.Constant` is true and a second `NFTA_SET_DESC` when `Set.Size > 0` or `Set.Concatenation` is true; `vendor/golang.org/x/sys/unix/ztypes_linux.go` defines 16-byte `NFT_REG_1..4` (`0x1..0x4`) and 4-byte `NFT_REG32_00..15` (`0x8..0x17`). | vendor/github.com/google/nftables/set.go AddSet, vendor/golang.org/x/sys/unix/ztypes_linux.go | verified: read `AddSet` in `vendor/github.com/google/nftables/set.go` and register constants in `vendor/golang.org/x/sys/unix/ztypes_linux.go` | 2026-12-18 |
| Linux `nf_tables` `tproxy` requires `prerouting` filter chains and TCP/UDP L4 matching, while `socket` (`nft_socket_validate`) is valid on `prerouting`, `input`, and `output` chains (and rejected on `forward` and `postrouting`). Both use `Family: AF_INET`/`AF_INET6` in `inet`, `ip`, and `ip6` tables; `tproxy` returns `NFT_BREAK` when no matching `IP_TRANSPARENT` socket exists (skipping trailing expressions such as `meta mark set`), and `socket` stores 1-byte `1` for `NFT_SOCKET_TRANSPARENT`. | https://github.com/torvalds/linux v6.12 net/netfilter/nft_tproxy.c, https://github.com/torvalds/linux v6.12 net/netfilter/nft_socket.c, internal/plugins/firewall/nft/tproxy_integration_linux_test.go TestTProxyEndToEndNetNS | verified: `TestTProxyEndToEndNetNS` passed on Linux `7.3.0-ze` inside Ze's QEMU guest, proving `AF_INET`/`AF_INET6` on `inet`, `ip`, and `ip6` tables (where `NFPROTO_UNSPEC` returned `EINVAL`), `exprFromName` + `NFTA_TPROXY_FAMILY` readback, live IPv4/IPv6 TCP and UDP `IP_TRANSPARENT` delivery, 1-byte `socket-transparent` matching on established transparent sockets, and `NFT_BREAK` skipping `mark-set` when the listener is closed; `nft_socket_validate` hook mask (`prerouting`, `input`, `output`) verified in Linux `net/netfilter/nft_socket.c`. | 2026-12-18 |
| External `policy address-group` sets (`SetFlagExternal`) survive unrelated `Apply` reloads and `PrepareTableRestore` rollbacks in place via `applyTableInPlace`, support live kernel readback via `readLiveSetFromKernel` with zero drift, and refuse incompatible pre-existing out-of-band kernel sets instead of wiping their live elements. (Correlated `address-pair-group` / PIPAPO pair sets and `firewall-concat-interval` were removed on 2026-12-20 in favor of separate `source-address` and `destination-address` terms.) | internal/plugins/firewall/nft/concat_external_set_integration_linux_test.go TestPIPAPOAndExternalSetPreservationNetNS, internal/plugins/firewall/nft/backend_linux.go findSurvivingStatefulSets, internal/plugins/firewall/nft/readback_linux.go readLiveSetFromKernel | verified: `TestPIPAPOAndExternalSetPreservationNetNS` (external set preservation subtest) covers live netlink writes, `readLiveSetFromKernel`, zero drift, reload/rollback survival, and incompatible external set refusal | 2026-12-20 |
| `lowerDestinationLocalMatch` compares `expr.Fib{ResultADDRTYPE: true}` against a 4-byte host-order `uint32` `unix.RTN_LOCAL` (`binaryutil.NativeEndian.PutUint32`), and `CONFIG_NFT_FIB_INET` enables `expr.Fib` address-type lookups in `family inet` tables across hooks. On Linux IPv4 (`net/ipv4/netfilter/nft_fib_ipv4.c` `nft_fib4_eval_type`), an address-type lookup with no interface flag, the form Ze writes, queries only `RT_TABLE_LOCAL` in v6.12 and v6.15 (`inet_dev_addr_type` with no device). From v6.16, and in v7.3, it queries the table of the VRF for a packet of a VRF member and `RT_TABLE_LOCAL` for any other (`inet_addr_type_dev_table`). It never reports `RTN_BLACKHOLE`, `RTN_UNREACHABLE`, or `RTN_PROHIBIT`; on IPv6 (`nft_fib6_eval_type`), all three are reported and `RTN_UNREACHABLE` also matches addresses with no route. | internal/plugins/firewall/nft/lower_linux.go lowerDestinationLocalMatch, internal/plugins/firewall/nft/lower_linux.go lowerFIBTypeMatch, internal/plugins/firewall/nft/fib_inet_mss_integration_linux_test.go TestFIBInetTCPFlagsAndMSSNetNS, https://github.com/torvalds/linux v6.12 net/netfilter/nft_fib_inet.c, https://github.com/torvalds/linux v6.12 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.12 net/ipv4/fib_frontend.c inet_dev_addr_type, https://github.com/torvalds/linux v6.12 net/ipv6/netfilter/nft_fib_ipv6.c nft_fib6_eval_type, https://github.com/torvalds/linux v6.15 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.16 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v7.3 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type | verified: `TestFIBInetTCPFlagsAndMSSNetNS` passed on Linux `7.3.0-ze` inside Ze's QEMU guest (`fib_inet_hooks_and_dual_stack`, `fib_ipv6_discard_types`, `tcp_flags_masked_and_none`, `mss_clamp_inet_parity`, `kernelcap_probe`), proving `CONFIG_NFT_FIB_INET` dual-stack `destination-local` and single/multi-type `fib` across all 5 hooks (`prerouting`, `input`, `forward`, `output`, `postrouting`), IPv6 `blackhole`/`unreachable` (explicit route and unrouted)/`prohibit` in `family ip6` and IPv6-only `family inet` terms, `tcp-flags none/syn,rst`, and dual-stack `family inet` MSS clamping; `nft_fib4_eval_type` / `inet_dev_addr_type` verified in Linux source. The VRF part and its versions were read in the v6.12, v6.15, v6.16 and v7.3 sources on 2026-12-22, not run. | 2026-12-22 |
| Linux v5.14, v6.1, v6.8, v6.12 and v6.15 refuse a flowtable that names a network device that does not exist, with `ENOENT`. Linux v6.16 and v7.3 accept it. | https://github.com/torvalds/linux v5.14 net/netfilter/nf_tables_api.c nft_netdev_hook_alloc, https://github.com/torvalds/linux v6.1 net/netfilter/nf_tables_api.c nft_netdev_hook_alloc, https://github.com/torvalds/linux v6.8 net/netfilter/nf_tables_api.c nft_netdev_hook_alloc, https://github.com/torvalds/linux v6.12 net/netfilter/nf_tables_api.c nft_netdev_hook_alloc, https://github.com/torvalds/linux v6.15 net/netfilter/nf_tables_api.c nft_netdev_hook_alloc, https://github.com/torvalds/linux v6.16 net/netfilter/nf_tables_api.c nft_netdev_hook_alloc, https://github.com/torvalds/linux v7.3 net/netfilter/nf_tables_api.c nft_netdev_hook_alloc | verified: read in the sources of these seven versions. Up to v6.15 the function looks for the one device of that name. From v6.16 it walks all devices and takes those that fit. Measured with nft 1.0.9 on Linux 7.4.0-ze: accepted. Measured with `TestIntegrationFlowtableWithoutItsCard` on 2027-01-02: refused with `ENOENT` on Debian's 6.12.122, accepted on Alpine's 6.18.58. | 2027-01-01 |
| The list of devices of a flowtable is optional in Linux v5.14, v6.1, v6.8, v6.12, v6.15, v6.16 and v7.3, and a flowtable with no device is accepted. | https://github.com/torvalds/linux v5.14 net/netfilter/nf_tables_api.c nft_flowtable_parse_hook, https://github.com/torvalds/linux v6.1 net/netfilter/nf_tables_api.c nft_flowtable_parse_hook, https://github.com/torvalds/linux v6.8 net/netfilter/nf_tables_api.c nft_flowtable_parse_hook, https://github.com/torvalds/linux v6.12 net/netfilter/nf_tables_api.c nft_flowtable_parse_hook, https://github.com/torvalds/linux v6.15 net/netfilter/nf_tables_api.c nft_flowtable_parse_hook, https://github.com/torvalds/linux v6.16 net/netfilter/nf_tables_api.c nft_flowtable_parse_hook, https://github.com/torvalds/linux v7.3 net/netfilter/nf_tables_api.c nft_flowtable_parse_hook | verified: read in the sources of these seven versions, with their `nf_tables_newflowtable`. Measured with `TestIntegrationFlowtableWithoutItsCard` on 2027-01-02, on 6.12.122 and 6.18.58: accepted. The hook number and the priority are required, and `NFTA_FLOWTABLE_HOOK_DEVS` is read only when it is there. | 2027-01-01 |
| When a network device is deleted, Linux v5.14, v6.1, v6.8, v6.12, v6.15, v6.16 and v7.3 take it out of each flowtable that holds it. Up to v6.15, a new device of the same name is not put back. In v6.16 and v7.3 it is. | https://github.com/torvalds/linux v5.14 net/netfilter/nf_tables_api.c nft_flowtable_event, https://github.com/torvalds/linux v6.1 net/netfilter/nf_tables_api.c nft_flowtable_event, https://github.com/torvalds/linux v6.8 net/netfilter/nf_tables_api.c nft_flowtable_event, https://github.com/torvalds/linux v6.12 net/netfilter/nf_tables_api.c nft_flowtable_event, https://github.com/torvalds/linux v6.15 net/netfilter/nf_tables_api.c nft_flowtable_event, https://github.com/torvalds/linux v6.16 net/netfilter/nf_tables_api.c nft_flowtable_event, https://github.com/torvalds/linux v7.3 net/netfilter/nf_tables_api.c nft_flowtable_event | verified: read in the sources of these seven versions, with their `nf_tables_flowtable_event`, not run. Up to v6.15 that function acts on `NETDEV_UNREGISTER` alone. From v6.16 it acts on `NETDEV_REGISTER` and `NETDEV_CHANGENAME` too. | 2027-01-01 |
| An nftables match on the name of the input or output device compares text, and looks for no device when the rule is added. A packet that has no such device is compared as if the name were empty. This holds in Linux v5.14, v6.1, v6.8, v6.12, v6.15, v6.16 and v7.3. | https://github.com/torvalds/linux v5.14 net/netfilter/nft_meta.c nft_meta_store_ifname, https://github.com/torvalds/linux v6.1 net/netfilter/nft_meta.c nft_meta_store_ifname, https://github.com/torvalds/linux v6.8 net/netfilter/nft_meta.c nft_meta_store_ifname, https://github.com/torvalds/linux v6.12 net/netfilter/nft_meta.c nft_meta_store_ifname, https://github.com/torvalds/linux v6.15 net/netfilter/nft_meta.c nft_meta_store_ifname, https://github.com/torvalds/linux v6.16 net/netfilter/nft_meta.c nft_meta_store_ifname, https://github.com/torvalds/linux v7.3 net/netfilter/nft_meta.c nft_meta_store_ifname | verified: read in the sources of these seven versions, with the cases `NFT_META_IIFNAME` and `NFT_META_OIFNAME` of `nft_meta_get_eval` and `nft_meta_get_init`, not run. Measured on Linux 7.4.0-ze alone, with nft 1.0.9 in a fresh network namespace: a rule on a device that does not exist is accepted. The empty name was not measured. | 2027-01-01 |
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply -->
<!-- source: test/firewall/tproxy-and-socket-match.ci -- end-to-end TPROXY and socket-transparent functional test -->
<!-- source: test/firewall/pair-and-external-sets.ci -- end-to-end external address-group set functional test -->
<!-- source: test/firewall/fib-inet-and-tcp-flags.ci -- end-to-end family inet FIB, IPv6 discard types, and masked tcp-flags functional test -->
<!-- source: test/firewall/tproxy-intercept-e2e.ci -- umbrella end-to-end dual-stack TPROXY router functional test -->
<!-- source: internal/plugins/firewall/nft/tproxy_umbrella_integration_linux_test.go -- TestTProxyInterceptUmbrellaEndToEndNetNS -->

## Empty interval sets

In an isolated network namespace bring up loopback. In an inet input chain
match UDP port 24444 with `ip saddr @hosts4 counter drop`, then
`ip6 saddr @hosts6 counter drop`, then count and accept that port.
Start with empty interval sets of type ipv4_addr and ipv6_addr.
Send one datagram each to listeners on 127.0.0.1 and ::1. Both arrived.
The counters read 0, 0, 2. Add each loopback address to its set and repeat.
Neither datagram arrived. The cumulative counters read 1, 1, 2.

## Per-table policy-group sets

Operator-declared sets under `firewall table <t> set <name>` are removed; static
reusable address, port, and interface lists live under `policy` instead. For
each lone `@<name>` reference on an address, port, or interface match,
`ParseFirewallConfig` builds a table-local `firewall.Set` directly inside the
referencing table via `TableSetCollector` (and policy routing builds its own
copies inside `ze_pr` using the same helpers), with no separate table-registry
owner and no held-back table:

- `pg4_<name>` (`ipv4_addr`, `flags interval`) and `pg6_<name>` (`ipv6_addr`,
  `flags interval`) for `policy address-group`
- `pgp_<name>` (`inet_service`, `flags interval` when any entry is a range) for
  `policy port-group`
- `pgi_<name>` (`ifname`) for `policy interface-group`
- `pgh_<sha256-hex>` fallback when the prefixed name would exceed 255 bytes
- `pg4__empty` and `pg6__empty` (`ipv4_addr`/`ipv6_addr`, `flags interval`, zero
  elements) when a present address leaf resolves to nobody or an empty
  complement

Mixed address lists (groups beside literals or multiple groups) collapse per
family into anonymous constant interval sets rather than generated named sets
for static lists, and into one private named interval set per table, term,
field, and family when any member is a sourced (`url` or `dns`) address group
(lowered directly by the firewall from the `address-group` owner's stored
datasets, with no separate table-registry owner).
The kernel-facing `firewall.Set` model retains its flags (`SetFlagInterval`,
`SetFlagTimeout`, `SetFlagConstant`, `SetFlagDynamic`, `SetFlagExternal`),
validation (`Set.Validate`), and
per-element timeout support for internal producers (CoPP, IRR, policy routes),
dynamic packet-filled sets, and externally populated sets.
<!-- source: internal/component/firewall/policy_group.go -- GroupSetPrefixIPv4, GroupSetPrefixIPv6, GroupSetPrefixPort, GroupSetPrefixInterface, GroupSetPrefixHash, EmptySetNameIPv4, EmptySetNameIPv6, GroupSetName, TableSetCollector -->
<!-- source: internal/component/firewall/sourced_group.go -- lowerSourcedAddressLeaf, resolveSourcedAddressList -->
<!-- source: internal/component/firewall/config.go -- ParseFirewallConfig, parseTableWithDatasets -->
<!-- source: internal/component/firewall/model.go -- Set, SetFlags, SetElement, Set.Validate -->

## Packet learning at capacity

The following experiment tests the kernel behavior behind the proposed
packet insertion action. Run it in a fresh Linux network namespace with
loopback up. Bind a UDP listener to 127.0.0.1 port 24444. In an IPv4
table create a set named `recent` of type `ipv4_addr` with flags
`dynamic,timeout`, size 1 and timeout 3 seconds. Use an input chain
with an accept policy. Send a datagram each second from 127.0.0.2,
127.0.0.2 and 127.0.0.3 in that order. Read the set after each packet.

1. With `udp dport 24444 add @recent { ip saddr } counter drop`, the
   counter reached two. The third packet reached the listener.
2. In a fresh namespace use `udp dport 24444 jump remember`. Put
   `add @recent { ip saddr }` and `counter drop` on separate lines
   in the regular chain `remember`. The counter reached three.
   The listener received no packets.

## Dynamic packet-learned sets and in-place reload

The firewall registers the `dynamic` source with `policygroup.RegisterPacketSetSource`. It augments `policy address-group` with a `dynamic` presence container carrying mandatory `family` (`ipv4` or `ipv6`), `timeout` (`1..86400` seconds), and `size` (`1..65536` entries). `BuildDynamicAddressGroupSet` creates one table-local `firewall.Set` per dynamic group with `SetFlagDynamic | SetFlagTimeout`, `Size`, `Timeout`, and `GroupName`. `lowerSet` writes `Dynamic`, `HasTimeout`, `Size`, and `Timeout` onto `nftables.Set`. `ValidateTables` enforces single-table ownership (`validateDynamicSingleTable`) and requires at least one `add-to-group` writer in that table (`validateDynamicTableWriters`). It also checks companion actions (`validateAddToGroupCompanions`) and bounds worst-case chain nesting to `maxJumpStackDepth` (16 frames, `validateTableJumpDepth`).
<!-- source: internal/component/firewall/dynamic_group.go -- parseDynamicPacketSet, BuildDynamicAddressGroupSet, validateDynamicSingleTable, validateDynamicTableWriters, validateAddToGroupCompanions, validateTableJumpDepth -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerSet -->

### Synthetic `_ze_dyn_` helper chains and single-counter accounting

Terms that write to a dynamic set with `add-to-group` or match several address alternatives per side lower through synthetic chains prefixed with `_ze_dyn_` (`DynamicHelperChainPrefix`). `refuseReservedDynamicChainPrefix` rejects operator chains carrying that prefix. `dynamicHelperCollector` allocates collision-checked `_act`, `_dst`, and `_src` chains inside the same table.

In the `_act` chain, `buildTermWithDynamicHelpers` places the `add-to-group` rule first and the final verdict rule second. `lowerAddToGroup` lowers `AddToGroup` to a network-header address load and `expr.Dynset` with `unix.NFT_DYNSET_OP_UPDATE` and the configured `Timeout`. That split makes sure that full-set saturation aborts only the insertion rule and never skips `accept`, `drop`, or `reject`. When a term has several source or destination alternatives, `_src` and `_dst` chains dispatch with `goto` so overlapping alternatives execute the action once.

To prevent double counting, `buildTermWithDynamicHelpers` sets `Term.SuppressCounter` on the operator jump rule, every `_src` and `_dst` rule, and the `_add` rule. `addChainRules` omits automatic anonymous `expr.Counter` and `Rule.UserData` when `SuppressCounter` is true. Only the final action rule in `_act` carries the counter and `Rule.UserData`.
<!-- source: internal/component/firewall/dynamic_group.go -- dynamicHelperCollector, buildTermWithDynamicHelpers, refuseReservedDynamicChainPrefix -->
<!-- source: internal/component/firewall/model.go -- DynamicHelperChainPrefix, IsDynamicHelperChain, Term, AddToGroup -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerAddToGroup -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- nftBatch.addChainRules -->

### In-place atomic reload and restore

When `Apply` or `PrepareTableRestore` updates an existing `ze_*` table that holds a surviving stateful (`SetFlagDynamic` or `SetFlagExternal`) set, the backend skips `DelTable`. It runs `applyTableInPlace` inside the same atomic netlink batch instead. `findSurvivingStatefulSets` keeps a dynamic set when its name, flags, key type, and `Size` match the kernel set (`Set.Timeout` does not need to match, so a timeout edit keeps live entries and their remaining deadlines while rewritten writer rules apply the new `expr.Dynset.Timeout`). For an `external` set, key type, concatenation, interval, dynamic, constant, timeout flag/value, and `Size` must all match; an incompatible pre-existing kernel set that does not match the prior Ze-managed external set is refused instead of silently wiped, while an explicit operator edit of `family`, `interval`, `size`, or `timeout` recreates the set cleanly.

Inside `applyTableInPlace`, the batch runs seven ordered steps:

1. Call `Conn.FlushChain` on every existing chain in the table to drop rule references.
2. Delete removed chains and base chains whose hook, priority, type, or policy changed.
3. Delete removed sets, non-stateful sets, and recreated dynamic/external sets, leaving every surviving stateful set untouched.
4. Delete old flowtables and conntrack helper objects.
5. Add desired non-stateful sets and new or recreated stateful sets, reusing surviving kernel sets directly.
6. Add desired flowtables, conntrack helpers, and new or recreated chains.
7. Add all desired rules to every desired chain.

Tables with no surviving stateful sets continue to use whole-table delete and recreate. Both candidate and rollback batches in `restore_linux.go` (`PrepareTableRestore`, `buildNftRestoreBatchInPlace`, `stageNftRestoreBatchInPlace`) share `applyTableInPlace` so stored-feed restores and rollbacks preserve live dynamic and external entries.
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply, findSurvivingStatefulSets, snapshotInPlaceTable, snapshotFromModelTable, nftBatch.applyTableInPlace -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- backend.PrepareTableRestore, buildNftRestoreBatchInPlace, stageNftRestoreBatchInPlace -->
<!-- test: internal/plugins/firewall/nft/dynamic_integration_linux_test.go TestDynamicSlidingExpiry, TestDynamicRebuild, TestDynamicJumpDepthKernelLimit -->

### Drift audit filtering and live show readback

`AuditTables` and `checkFirewallDrift` compare `LastApplied()` against `Backend.ListTables()` by table presence, operator chain count, per-chain term count, and kernel-present set compatibility (ignoring `SetFlagExternal` kernel-bit absence and skipping runtime elements on `SetFlagDynamic` and `SetFlagExternal` sets). `checkFirewallDrift` compares nothing and answers `unavailable` on a backend that does not read its dataplane (`RecordOnlyBackend`, which VPP is). To keep synthetic chains out of drift comparisons, `readTables` (`fillChains` and `raiseTableChains`) filters out `_ze_dyn_` chains. It also recovers each lowered operator term's name from its helper action rule's `Rule.UserData` and collapses consecutive kernel rules carrying the same non-empty `Rule.UserData` term name (such as IPv4/IPv6 rules split from one `family inet` `tproxy` or `dscp-set` term) back into one raised term while keeping unnamed foreign rules separate. Runtime-learned and externally populated set elements do not trigger drift.

Learned and externally populated entries live only in the kernel and never in `LastApplied()`. For `SetFlagDynamic` and `SetFlagExternal` sets, `handleShowFirewallGroup` and `handleShowFirewallRuleset` query `ReadDynamicSetElements` and `readLiveSetFromKernel`. `raiseKernelSet` decodes `Set.Size`, `Set.Timeout`, and per-element remaining `Expires` durations from kernel readback over netlink so operators can inspect live occupancy and remaining lifetimes.
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- backend.readTables, backend.fillChains, raiseTableChains, raiseRule, backend.fillSets, backend.ReadDynamicSetElements, backend.readLiveSetFromKernel, raiseKernelSet -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallRuleset, handleShowFirewallGroup, readLiveDynamicSetElements, readLiveSet -->
<!-- source: internal/component/firewall/audit.go -- AuditTables -->
<!-- source: internal/component/firewall/drift.go -- checkFirewallDrift -->

## Rule 1: the backend loads on demand

A config with `control-plane-protection` and no `firewall {}` block never loaded
the kernel firewall backend, so `ApplyAll` returned "backend not loaded" and copp's apply
failed. `ApplyAll` now loads the OS-default backend when a producer registers
tables and no firewall section loaded one. `LoadBackend` was split so `ApplyAll`
can load atomically while it holds the backend mutex. The fix sits at the shared
altitude, so every registry consumer gets it.

### Backend capability checks apply to every producer

Config verification of the `firewall` block alone cannot protect plugin-owned
tables: CoPP, IRR interface bindings, VRRP, DDoS responders and other producers
register tables without passing through the firewall config parser. Two
mechanisms cover every producer:

- **Config-time producer verification (`firewall-producer-tables`).** Producers
  whose table shape is determined by the candidate configuration (CoPP and
  `firewall-irr` interface bindings) register a `ConfigTableBuilder` with
  `firewall.RegisterConfigTableBuilder` from `init()`. The firewall component
  registers the `firewall-producer-tables` original-tree validator, which
  resolves the candidate's firewall backend (the written leaf or the YANG
  schema default), runs every registered builder over the candidate tree, and
  runs that backend's verifier over the resulting tables, joining every
  refusal. Because `ValidateCustomSections` runs original-tree validators in
  `LoadConfig` (at boot and reload), in `ze config validate`, and at editor
  commit, incompatible producer tables are refused before any plugin starts.
- **Apply-time verification in `ApplyAll`.** Producers that build tables only
  at runtime (such as `ddos-local`, `flowspec`, and `anomaly-shape`) are judged
  when `ApplyAll` runs the selected backend's registered verifier against the
  merged desired tables before calling `Backend.Apply`. A refusal leaves the
  applied snapshot unchanged and must not program a partial interpretation. For
  example, VPP cannot represent VRRP's host packet-type predicate; silently
  omitting it would turn a unicast-only discard into a broader drop.

<!-- source: internal/component/firewall/producer_verify.go -- ConfigTableBuilder, RegisterConfigTableBuilder, verifyProducerTables -->
<!-- source: internal/component/firewall/register_producer_verify.go -- init -->
<!-- source: internal/plugins/copp/register_table_builder.go -- buildCoppTablesFromTree -->
<!-- source: internal/component/firewall/plugins/irr/irr.go -- buildIfaceBindingShapeTables -->


## Rule 1a: one call changes a set and applies it

An owner that registers and applies calls `ApplyTables(owner, tables)`. It puts the new
tables in place of the owner's old ones, merges every owner, and applies the result in one
hold of `reconcileMu`. The registry gets the new tables only after the answer. So an owner
that reconciles meanwhile never applies a set that was refused. Between a `RegisterTables`
and an `ApplyAll` it can, and after a refusal the refused tables stay registered and fail
every later reconcile.

A nil set withdraws the owner. An owner that needs the kernel state before it goes on reads
the answer, which is `ReconcileApplied` or `ReconcileQueued`.

| Answer of the apply | `ApplyTables` with tables: the owner has | `ReplaceTables`: the owner has |
|---------------------|------------------------------------------|--------------------------------|
| Applied | The new tables | The new tables |
| Queued behind a filter restore or a disconnected backend (`ErrBackendNotReady`) | The new tables (marked unanswered). When a restore replaces this owner's tables, nothing changes and the restore decides | The same |
| The table name is refused | The previous tables, and nothing was applied | The same |
| The verifier refused, or the dataplane did with a plain error | The previous tables, or the last accepted ones when the previous got no verdict | The previous tables |
| `sdk.ErrRunningConfigLost`: the dataplane holds neither set for certain | The same as for a refusal, and the caller MUST call `ApplyAll` | The previous tables, and the caller MUST reconcile |
| No backend is loaded, or the default one did not load | The new tables, which the next reconcile applies | The previous tables |
| `ErrKernelTimeout` or `ErrApplyUnconfirmed`: the dataplane did not confirm | The new tables, which the next reconcile applies | The previous tables |
| Any error of a withdrawal | None | The previous tables, but none when the contributing process has ended |

`ReplaceTables` is for a caller that reports the change as refused after any error. The new
tables are then not the running ones, and the registry holds what it held before the call.
Contributed tables use it. The firewall engine applies the same rule to its own tables. Both
apply the previous tables again when the kernel can hold another set.

copp and firewall-wireguard call `ApplyTables` when they start, because they have no earlier
config to go back to. For a commit they call `ReplaceTables`. After a lost answer they apply
the tables of the running config again with `ApplyTables`. The error of the commit then says
whether those tables are active or wait for a filter restore.

The FlowSpec bridge follows the middle column, and applies a change that got no answer again
every 30 seconds. ddos-local and anomaly-shape do so every 10 seconds, and take a refused rule
out of the registry.

The VPP firewall backend follows the same 30-second pattern whenever any pass or link raise
gets no answer while non-open-commit VPP links wait and VPP stays connected (`restoredFollower`).
`IsMissingAnswer` tests for `ErrKernelTimeout` or `ErrApplyUnconfirmed` anywhere in the error
chain — including inside `sdk.ErrRunningConfigLost` — separately from `refusedTables` so
fallback still runs for queued tables while the retry worker and `doctor-firewall-reapply`
treat the failure as a missing answer rather than a refusal. Any failed pass or unanswered
link raise while waiting links remain down raises `doctor-firewall-reapply` from `applyPass`
after releasing `reconcileMu`, whoever started the pass, and clears it only when a pass
succeeds with no link-raise error.
<!-- source: internal/plugins/copp/apply.go -- startPolicy, replacePolicy -->
<!-- source: internal/component/firewall/plugins/wireguard/apply.go -- startTables, replaceTables -->
<!-- source: internal/component/firewall/answer.go -- AnswerPutBack, JoinPutBackFailure -->
<!-- source: internal/plugins/flowspec-firewall/apply.go -- settle, retryRules -->
<!-- source: internal/component/firewall/registry.go -- ApplyTables, ReplaceTables, applyOwnerTables, applyPass -->
<!-- source: internal/component/firewall/reapply.go -- IsMissingAnswer, ReapplyBackend, raiseReapplyFailure -->
<!-- source: internal/component/firewall/reconcile_pass.go -- candidateRule, reconcilePass.keeps, queueCandidate, reportLinkHoldOutcome, recordPassReports -->
<!-- source: internal/plugins/firewall/vpp/restored_linux.go -- restoredFollower, followRestoredInterfaces -->
<!-- source: internal/component/firewall/contribution.go -- replaceContributedTables, withdrawContributedTables -->
<!-- test: internal/component/firewall/late_refusal_test.go TestReplaceTablesChangesNothingAfterAnError, TestReplaceTablesRegistersWhatIsAccepted -->
<!-- test: internal/component/firewall/not_ready_test.go TestMissingAnswerIsNotTheFallbackTest, TestReapplyFindingFromAnyPassWhileLinksWait -->
<!-- test: internal/plugins/firewall/vpp/restored_linux_test.go TestReapplyTriesAgainAfterNoAnswer -->
<!-- test: internal/component/firewall/apply_tables_test.go TestApplyTablesKeepsWhatWasNotRefused, TestApplyTablesRefusesAForeignName, TestApplyTablesDuringARestore, TestApplyTablesOvertakenByARestore -->
<!-- test: internal/component/firewall/engine_refused_commit_test.go TestRefusedCommitIsNeverSeenByAnotherOwner -->

### Tables that got no verdict

Tables that `ApplyTables` keeps after a missing answer, or that any owner (including the firewall engine) queues behind a filter restore or a disconnected backend (`ErrBackendNotReady`), got no verdict. The registry marks them. It also holds the last tables of each owner that the dataplane accepted. An accepted pass of any owner confirms the marked tables. A withdrawal deletes both records.

The dataplane can refuse the marked tables later. They must not then block another owner or lock the operator out of a VPP router:

- When a pass is refused and another owner has marked tables (or a reapply runs while queued configuration tables wait for a verdict), the pass runs once more with the accepted tables of each marked owner.
- When the second try is accepted, that owner is back on its accepted tables, or has none. Ze raises `doctor-firewall-late-refusal`, which names the owner, the refused tables, and the reason (stating no answer rather than a refusal when `IsMissingAnswer` is true for the failed first try).
- When the refused owner is the firewall configuration (`firewall`) and an earlier configuration was accepted, the fallback pass applies that previous firewall, marks and releases the waiting VPP links, and raises a clearable `doctor-firewall-late-refusal` warning naming the refused tables, VPP's reason, and the links that came up with the previous firewall. Its fix instructs the operator to correct the configuration and commit before Ze restarts (never to restart the firewall plugin), because the saved configuration still holds the refused rules and Ze does not start with them. That warning stays across other owners' applies until the next accepted configuration commit clears it.
- When the refused owner is `firewall` and no earlier configuration was accepted, the fallback pass does not mark links (`mayMark` is false), waiting links stay admin down and receive terminal `interface/down`, and `doctor-firewall-late-refusal` names the refused tables, the waiting links, the reason, and the same before-restart fix.
- When the second try is refused too, the marked tables stay registered; on VPP, waiting links stay admin down with terminal `interface/down` and `doctor-firewall-reapply` reports the waiting links and the reason with fix `correct what the error names, then commit`.

An owner can also have its new tables refused while its own previous ones are marked.
`ApplyTables` then goes back to the accepted ones and applies them. When that apply fails, the
error carries `sdk.ErrRunningConfigLost`.

When the engine or contributed tables put the previous tables back, a refusal of those tables
is an error, and they stay registered. The put-back takes them from the registry when it has
the writer. So it does not undo tables that were applied after the commit failed.
<!-- source: internal/component/firewall/reconcile_pass.go -- applyOnce, reconcilePass.fallBack, reconcilePass.settle, confirmTables, reportLateRefusal, reportConfigLateRefusal, putBackTables, reconcilePass.readAgain -->
<!-- test: internal/component/firewall/late_refusal_test.go TestApplyTablesRefusedAfterNoAnswer, TestApplyTablesThatCannotGoBackSaysSo, TestUnansweredTablesDoNotBlockAnotherOwner, TestRefusedTablesLeaveTheUnansweredOnesOfAnotherOwner, TestWithdrawalForgetsTheRecords, TestAnotherOwnersPassConfirmsAnUnansweredSet, TestPutBackAnswersTheRefusalOfItsTables, TestPutBackAppliesTheNewestTables -->
<!-- test: internal/component/firewall/not_ready_test.go TestNotReadyBackendQueuesTheTables, TestLateRefusalReleasesWithThePreviousFirewall -->

## Rule 2: a producer's table name carries the `ze_` prefix

The kernel firewall backend uses `firewall.Table.Name` verbatim and adds nothing. It
reconciles and deletes only kernel tables whose name starts with `ze_`. A table
registered under a bare name is therefore outside every sweep: a withdraw leaves
it installed, and the next reconcile adds a second copy of each rule to it
instead of replacing it.

**The rule is now enforced, not conventional.** `RegisterTables` refuses a name
that does not carry the prefix and returns an error to the producer, so a bare
name never reaches the kernel and the producer is told rather than losing its
rules quietly.

| Producer | Registry owner | Name | Where it is set |
|----------|----------------|------|-----------------|
| firewall engine | `firewall` | `tableNamePrefix + name` | `ParseFirewallConfig` |
| conntrack helpers | `conntrack-helpers` | `ze_conntrack_helpers`, `ze_conntrack_helpers_ip` | `conntrackHelperTableInet`, `conntrackHelperTableIP` |
| VRF conntrack zones | `vrf-conntrack` | `ze_vrf_conntrack` | `vrfConntrackTableName` |
| policy-routes | `policy-routes` | `ze_pr` | `policyRoutingTable` |
| copp | `copp` | `ze_copp` | `coppTableName` |
| ddos-local | `ze_ddos-local` | `ze_ddos-local` | `tableName` |
| firewall-irr | `firewall-irr` | `ze_irr_iface`, and sets into config names via `tableNamePrefix` | `ifaceTableName` |
| firewall-wireguard | `firewall-wireguard` | `ze_wireguard_source_access` | `tableName` |
| FlowSpec bridge | `flowspec` | `ze_flowspec` | `tableName` |
| anomaly-shape | `anomaly-shape` | `ze_anomaly-shape`, `ze_anomaly-shape6` | `tableNameV4`, `tableNameV6` |
| gtsm | `gtsm` | `ze_gtsm` | `filterTableName` |
| IKE tunnel-source guard | `ike-source-guard` | `ze_ipsec_source_guard` | `sourceGuardTableName` |
| VRRP accept filter | `vrrp` | `ze_vrrp` | `acceptFilterTableName` |
| VRRP owner filter | `vrrp-owner` | `ze_vrrp_owner_arp`, `ze_vrrp_owner_nd` | `ownerFilterARPTableName`, `ownerFilterNDTableName` |
| VRRP backup filter | `vrrp-backup` | `ze_vrrp_backup` | `backupFilterTableName` |
| IPv6 reverse-path check | `iface-rpf`, reservation only | `ze_iface_rpf` | `rpfTableName` |

<!-- source: internal/component/firewall/registry.go -- RegisterTables -->
<!-- source: internal/component/firewall/conntrack_helpers.go -- conntrackHelperTableInet -->
<!-- source: internal/component/firewall/conntrack_zones.go -- vrfConntrackTableName, BuildVRFConntrackTables -->
<!-- source: internal/component/firewall/plugins/wireguard/table.go -- tableName, buildTables, buildTablesFromTree -->
<!-- source: internal/component/firewall/plugins/wireguard/register_tables.go -- init -->
<!-- source: internal/component/firewall/plugins/wireguard/register.go -- init, runWireguardPlugin -->
<!-- source: internal/component/firewall/plugins/wireguard/doctor.go -- checkWireguardAccessTable -->
<!-- source: internal/component/firewall/plugins/wireguard/yang/ze-firewall-wireguard-conf.yang -- augment /iface:interface/iface:wireguard -->
<!-- source: test/firewall/wireguard-source-access.ci -- the reserved table applied, its port and default drop traced, and the table withdrawn with its lists -->
<!-- source: internal/component/ike/engine/source_guard.go -- sourceGuardTableName -->
<!-- source: internal/plugins/vrrp/ownerfilter.go -- ownerFilterARPTableName -->
<!-- source: internal/plugins/vrrp/acceptfilter.go -- acceptFilterTableName -->
<!-- source: internal/plugins/vrrp/backupfilter.go -- backupFilterTableName -->
<!-- source: internal/component/gtsm/gtsm.go -- filterTableName, FilterTables -->
<!-- source: internal/plugins/copp/translate.go -- coppTableName -->
<!-- source: internal/plugins/ddos/local/responder.go -- tableName -->
<!-- source: internal/plugins/flowspec-firewall/state.go -- tableName -->
<!-- source: internal/plugins/anomaly/shape/match.go -- tableNameV4 -->
<!-- source: internal/plugins/iface/netlink/register_tables.go -- rpfTableName, rpfTableOwner -->
<!-- source: internal/plugins/iface/netlink/rpf_linux.go -- ReplaceIPv6RPF -->

The IPv6 reverse-path check is the one producer outside the registry: the
iface kernel backend writes its ip6 table directly over netlink
(`ReplaceIPv6RPF`) and never calls `RegisterTables`, so the kernel firewall backend never
reconciles it. Its owner exists only to reserve the name (Rule 2b).

Four producers shipped bare names: copp, ddos-local, the FlowSpec bridge and
anomaly-shape. Each leaked its table. The other three carried the prefix from
their first commit, so those four are the whole population and `legacyTables`
holds an entry for each of them: `copp`, `ddos-local`, `flowspec`,
`anomaly-shape` and `anomaly-shape6`. `ddos-local` picks its family from the
victim prefix and its chain from the hook, so it is one name in two families
with two chains.

## Rule 2b: a producer's table name is reserved

`ApplyAll` merges tables of the same name and family from different owners, so
an operator table `vrrp_owner_nd` (kernel name `ze_vrrp_owner_nd`) used to be
merged into the VRRP owner table, giving one kernel table two owners' base
chains. Each producer above therefore reserves its own
names with `firewall.MustReserveTableNames(owner, control, names...)`, called
from the `init()` of its own `register_tables.go` (the firewall engine reserves
the conntrack-helper and VRF conntrack-zone tables from `register.go`, and the
iface kernel backend reserves `ze_iface_rpf`, which it writes without the
registry). The firewall
component holds no list of producers: a producer that is compiled out reserves
nothing, and it then installs no table for an operator table of that name to
merge with.

The `control` is a `firewall.TableControl`: the plugin that writes the table,
what decides its rules in the operator's words, and the exact command that
shows that state. Each field is required, and an empty one panics at `init()`.
A producer rewrites its table whenever that state changes, so an nft rule an
operator adds there does not last, and the config editor cannot reach the
table at all. `firewall.TableControlOf(name)` answers the control for a kernel
name, and false for a `ze_` table no producer reserved, which is a table of the
operator's firewall config. The IPsec ESP form fast path names it when a rule
in such a table keeps the fast path off (`docs/guide/ipsec.md`, "Both ESP wire
forms"). The reservations are filled from `init()`, so every process of the ze
binary holds the same set, a forked plugin's included.

Two checks read the reservation:

| Check | Where | What it refuses |
|-------|-------|-----------------|
| Registry | `RegisterTables` | A table name another owner reserved, before the registry changes, naming both owners; the reserving owner keeps its tables |
| Operator config | `refuseReservedTableNames`, from `parseAndVerifyFirewallSections` and the configure path | An operator table whose kernel name any owner reserved, in any family, whether or not that owner is active, naming the table, its kernel name and the owner |

The reservation also decides the name a verify refusal prints
(`Table.OperatorName`), in the shared checks and in the VPP verifier alike. A
table of the firewall config is named as the operator wrote it (`lan-arp`,
never `ze_lan-arp`). A reserved table keeps its kernel name (`ze_copp`),
because the operator configured no table of that name. The VPP verifier puts
what decides the table's rules in front of such a refusal, from the
reservation's `Decides`: `the rules of table "ze_copp" follow the
control-plane-protection section of the configuration: ...`. A failure the
backend meets while it programs a table keeps the kernel name.

A configured name has at most 252 characters, because the kernel takes 255 and
`ze_` is added. The schema accepts up to 255, so verification refuses the rest,
with the configured name, its length and a `rename` command.
<!-- source: internal/component/firewall/reservation.go -- Table.OperatorName -->
<!-- source: internal/component/firewall/model.go -- Table.Validate, refuseLongTableName -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- Verify, termLocation -->
<!-- test: internal/component/firewall/reservation_test.go TestVerifyRefusalNamesTheOperatorTable -->

A name nobody reserved stays shareable: `firewall-irr`
registers sets into an operator table's name, and `ApplyAll` merges them as
before. A second owner reserving a held name panics at init, because it is a
defect in that package.
<!-- source: internal/component/firewall/reservation.go -- TableControl, MustReserveTableNames, TableControlOf, refuseForeignReservations, refuseReservedTableNames -->
<!-- source: internal/component/firewall/engine.go -- parseAndVerifyFirewallSections -->

## Rule 2a: the tables those builds left are removed once

Renaming a producer does not reach a table already in the kernel, so an upgraded
router keeps enforcing the rules its previous build installed, for the life of
the box. `legacy_tables.go` names what those builds wrote and the backend
deletes each one, logging that it did.

**Once means once.** The removal runs on the FIRST reconcile of the process and
on no later one, gated on `LegacySweepPending`. Every current producer carries
the prefix and `RegisterTables` refuses a bare name, so a table that appears
under a legacy name while ze is running belongs to somebody else by
construction. This is a migration with an end, not a standing rule that deletes
a matching table in every release from here on.

The decision needs three facts together -- the name, the address family, and
every chain the table holds -- because these names are ordinary words and
another tool that programs nftables can use one of them. Deleting that tool's
table would be worse than the stale rule the removal exists to clear.

The chain test reads names and nothing else: it does not read the hook, the type
or the priority. `ingress` and `input` are generic, so a foreign table whose
chains happen to carry only names ze used still matches. The one-shot gate is
what bounds that residual, because it limits the candidates to tables already in
the kernel when ze started.

One case needs its own trigger. The removal runs inside `Backend.Apply`, and
`ApplyAll` returns before it reaches a backend when the merged desired set is
empty and none is loaded. A box with no `firewall {}` section, whose FlowSpec
source has stopped announcing, therefore gets no reconcile at all. An owner whose
own registration is event-driven must reach a backend at startup even when no
fresh rule exists. The anomaly-shape responder runs one empty reconcile while
the legacy removal is pending. The FlowSpec bridge and ddos-local instead
claim their current table names with empty tables, then withdraw those claims
(Rule 4). Their first reconcile always has a non-empty desired set, so it also
triggers legacy removal. copp registers its table whenever it is configured,
which likewise drives a reconcile of its own.

Remove an entry from `legacy_tables.go` when no supported upgrade path starts
from a build that wrote it. The file is written to be deleted.

<!-- source: internal/component/firewall/legacy_tables.go -- legacyTables, IsLegacyTable, legacySweepPending -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- Apply, isLegacyTable -->
<!-- source: internal/plugins/ddos/local/register.go -- clearStaleDropRule, the start-of-process reconcile -->

## Rule 3: teardown belongs to the firewall engine, gated by config

A daemon stop ends the plugins in the reverse of their start order
(`ProcessManager.StopByTier`), so copp, policy routing, ddos-local and BGP end
before the firewall engine. That order is not a promise. One time limit, 3
seconds, covers all the plugins. When it ends, Ze signals the plugins that are
left without a wait between them. When Ze has no start order to reverse, it stops
them all together. A withdraw that copp makes after its own `Run` can therefore
still meet the firewall engine's `CloseBackend`. Once the backend is closed, the
table cannot be removed: a fresh backend refuses to delete a `ze_` table that is
not in its own applied set.
<!-- source: internal/component/plugin/process/manager.go -- StopByTier -->
<!-- source: internal/component/plugin/process/manager_shutdown.go -- stopTiers -->
<!-- source: internal/component/plugin/process/exit_grace_norace.go -- pluginStopGrace -->

The `flush-on-shutdown` boolean leaf, default true, drives `FlushAllTables` from
the engine's post-`Run` path. One ordered actor holds a live backend and runs
before `CloseBackend`, so there is no race. copp's own withdraw was removed.
Removing the config while the daemon runs still withdraws through
`OnConfigApply`.

**The default behavior changed.** An orderly stop now removes every ze-owned nftables
table. Set `firewall { flush-on-shutdown false; }` to use ze as a one-shot
provisioner that programs rules and exits. The leaf does not
depend on BGP graceful restart. A planned restart (`ze request restart`) is an orderly
stop too, so it removes the tables, and the next start programs them again.

**Keep-on-crash is automatic.** The teardown runs on the orderly-stop path only.
SIGKILL, a panic and a power loss all bypass it, so the tables persist.

Policy routing owns kernel state outside the tables, its ip rules and auto
routes, which no flush of the firewall engine reaches. It withdraws them, and its
table, after its own `Run`, and asks `FlushOnShutdownEnabled` first. With the
option false a daemon stop leaves all of it, and a `bye` with the reason
`removed` withdraws it whatever the option says. The next start with a policy moves from
what was left. When the firewall refuses to remove the table while the daemon runs on, the
rules and routes stay with it, and the worker of policy routing tries again.

The nftables backend deletes only a table it knows it made. It therefore also notes the
tables of a batch that was sent and whose answer Ze could not read, whatever the reason,
because the kernel may have taken it. The next reconcile without such a
table deletes it, for every owner. A batch the kernel refused adds nothing. The external
sets of such a batch are noted beside the earlier ones, so Ze recreates its own set whichever
attributes the kernel has, and does not refuse it as one that another program changed. A
filter restore knows the same sets.
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- batchUnconfirmed -->
<!-- source: internal/plugins/firewall/nft/lost_answer_linux.go -- noteLostBatch, setsKnownBeforeRestore -->
<!-- test: internal/plugins/firewall/nft/lost_answer_linux_test.go TestNftRestoreKnowsTheSetsOfALostBatch, TestNftApplyLateAnswerKeepsTheTablesKnown, TestNftLostBatchKeepsTheSetsKnown, TestNftLateAnswerSaysTheRulesMayBeActive, TestBatchUnconfirmed -->

A start with no policy does not load the plugin, so a boot effect of policy routing
(`registry.Registration.BootEffect`) removes the table, the rules and the routes. It
deletes the table through nftables itself and not through this registry
([policy routing](../policyroute/policy-routing.md#what-a-stop-leaves-and-the-start-that-follows-it)).
<!-- source: internal/plugins/policyroute/installer.go -- policyState.stop -->
<!-- source: internal/plugins/policyroute/left.go -- policyState.removeLeftAtStart -->

ddos-local carries a per-plugin post-`Run` withdraw again, and it is NOT an
exception to this rule. It exists for the stop where the daemon lives on. The
parent `ddos` block deleted stops the plugin while the firewall engine keeps
running. The withdraw is then the only thing left that can take the drop out.
At a DAEMON stop it is best-effort and promises nothing. ddos-local depends on the
firewall, so it stops first and its withdraw normally finds a live backend. The
time limit above can end before that withdraw does. What holds in every case is
Rule 4.
<!-- source: internal/plugins/ddos/local/register.go -- Dependencies -->

The firewall engine parses `flush-on-shutdown` only when a `firewall` section is
present. A copp-only config keeps the package default of true. `atomic.Bool`
zeroes to false, so the fail-safe default needs a `Store(true)` at init.

The engine also runs with no `firewall` section: as the dependency of copp,
policy routing or ddos-local, and for `system conntrack`, its second config
root, which carries the conntrack helper tables. A daemon stop flushes every
owner's tables there too. What narrows the flush is why the engine stops, never
what the config holds:

| Stop | How the engine learns of it | What it removes |
|------|-----------------------------|-----------------|
| The daemon stops | The connection closes with no `bye` | Every owner's tables |
| `request plugin restart firewall` | The same | Every owner's tables, and the next engine start gives the other owners theirs back |
| A reload removes the plugin while the daemon lives on | A `bye` with the reason `removed` | Its own two owners: the firewall tables and the helper tables |

The engine cannot tell the first two stops apart, but only a restart is followed
by another engine start in the same process. `FlushAllTables` therefore keeps
what it took from each owner, and that start registers it again and reconciles,
also when the new engine's own config is idle or refused. An owner that
registered or withdrew in between keeps what it said last. Between the stop and
that reconcile no Ze table filters, so a restart of the firewall plugin opens a
short gap in copp's protection.

On VPP (`firewall.LinkHoldBackend`), `FlushAllTables` also invokes
`OnLinkHoldFlush`, which drops every filtered mark in `vpp.LinkHold`, and resets
the registry's `configRegistered` and `configAccepted` state. Links that are
already up stay up untouched (keeping the same restart gap as on the kernel),
while any link asking to go up from then on waits until the restarted firewall
engine registers and applies its configuration again; readmitted tables from
other owners do not mark or release links in the meantime, and any waiting
tunnel keeps its `ze-hold/deny` ACL at the front of its input vector through the
flush.
<!-- source: internal/component/firewall/backend.go -- LinkHoldBackend -->
<!-- source: internal/component/firewall/registry.go -- FlushAllTables, readmitFlushedTables, settleConfigRegistrationOnApply -->
<!-- source: internal/plugins/firewall/vpp/link_hold_linux.go -- OnLinkHoldFlush -->
<!-- source: internal/component/firewall/engine.go -- configureAfterFlush -->
<!-- test: internal/component/firewall/engine_restart_test.go TestEngineRestartGivesOtherOwnersTheirTablesBack -->
<!-- test: internal/component/firewall/link_hold_test.go TestFlushDropsEveryMark -->

The last stop is narrow because copp and policy routing may still hold their
tables, and a full flush would take them away. The engine then leaves the
backend loaded, so those owners can still change and withdraw their tables. With
the backend closed, a withdrawal would apply nothing and leave the table in the
kernel. A daemon stop after that flushes nothing, because no engine runs. When a
later reload brings a `firewall` section back, the engine loads a new backend in
place of the kept one. The new one does not know a table whose withdrawal failed
on the kept one, so it never deletes that table. Remove it with
`nft delete table <family> <name>`. This stop happens only with no
`firewall` section: a plugin stops on a reload only when the new config holds
none of its roots, so with a `firewall` block left in place the engine keeps
running, and the reload's apply withdraws the helper tables while the firewall
tables stay.
<!-- source: internal/component/firewall/engine.go -- runEngine, flushOnStop -->
<!-- source: internal/component/firewall/backend.go -- LoadBackend -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- shouldDeleteTable -->
<!-- test: internal/component/firewall/engine_removed_backend_test.go TestRemovedEngineLeavesOtherOwnersABackend -->
<!-- source: internal/component/plugin/server/startup_removal.go -- Server.notifyPluginRemoval -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- rootRemovalStopsOwner -->

## Rule 4: an attack-response table is cleared at the next start

A ddos-local drop rule is not persistent state. It is an attack response, and a
reboot is one of the ways an operator clears state. So it MUST NOT survive the
process that installed it.

The exit path cannot deliver that, for the reason Rule 3 gives. The next engine
start runs `clearStaleDropRule` at the beginning of ddos-local's `OnConfigure`,
before responder creation and event subscription. ddos-local declares a firewall
dependency. `runPluginPhase` starts all engines before their handshakes, then
completes each dependency tier before the next. Only the configure boundary
therefore guarantees that the firewall engine has selected and applied its backend.
A sweep before `sdk.NewWithConn` can autoload the OS default before the operator's
firewall config arrives. Reload uses verify/apply and does not repeat the sweep.
<!-- source: internal/component/plugin/server/startup.go -- runPluginPhase -->
<!-- source: internal/component/firewall/engine.go -- runEngine -->
<!-- source: internal/plugins/ddos/local/register.go -- runEngine -->

On the kernel backend, the sweep does two reconciles:

1. Register a table carrying the name and no chains, then reconcile. The backend
   deletes whatever it finds under that name, and creates the empty table.
2. Withdraw the name, then reconcile again. That removes the empty table the
   first reconcile created.

Both are needed, and the reason is `shouldDeleteTable`. It deletes a `ze_` table
only when the name is in the desired set or in this backend instance's applied
map. A fresh process's applied map is empty. So a reconcile that does not CLAIM
the name leaves the stale table where it was. A claim that is never withdrawn
leaves an empty table of ze's own.

`desiredNames` is keyed by name alone, so one claim reaches the ip table and the
ip6 table together. That is what a responder which picks its family from the
victim prefix can leave behind.

The claim is withdrawn even if the first reconcile fails. Failures are logged
with their stage, and startup continues so the detector can still report attacks.
If the first reconcile succeeded but the second failed, an empty table can remain
without the original drop. Both reconciles retain every other owner's desired rules.

ddos-local makes the same two reconciles while it runs, when it withdraws a drop and the
backend that took the drop is not the loaded one. With no backend loaded, a withdrawal
answers success and reaches no kernel. The claim loads the default backend. A backend
loaded since then has an empty applied map, as in a fresh process.
<!-- source: internal/plugins/ddos/local/drop.go -- withdrawDrop -->
<!-- test: internal/plugins/ddos/local/drop_test.go TestRemovalAfterTheBackendClosedReachesTheKernel, TestRetriedRemovalOnANewBackendReachesTheKernel -->

GTSM does the same two reconciles for a `ze_gtsm` table of an earlier process, when
its first set owes no table. It reads nftables first, and does nothing when the
table is not there, because a router without TTL security loads no backend
([What a stop leaves](../gtsm.md#what-a-stop-leaves)).
<!-- source: internal/component/gtsm/gtsm.go -- clearEarlierFilter -->

<!-- source: internal/plugins/ddos/local/register.go -- clearStaleDropRule -->
<!-- source: internal/component/firewall/registry.go -- RegisterTables, ApplyAll -->

VPP discovers actual owned ACL indexes on every `reconcileWithOps`, including
the firewall engine's initial apply. `discoverACLs` adopts desired `ze/` ACLs
for in-place updates. `bindACLs` removes stale and duplicate owned indexes
from every live interface while preserving foreign input and output ACLs;
`removeReplaced` then deletes only the detached objects. Discovery, binding
and deletion failures fail the apply rather than declaring cleanup successful.
The nftables ownership explanation above does not establish that a VPP drop survives
an incorrectly ordered ddos-local sweep.
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- reconcileWithOps, discoverACLs -->
<!-- source: internal/plugins/firewall/vpp/reconcile_linux.go -- bindACLs, removeReplaced -->

The FlowSpec bridge uses the same two-reconcile ownership claim at initial
configuration, after its firewall dependency has configured the backend. It
then subscribes and requests the authoritative selected-route replay. This
removes a stale `ze_flowspec` table even when no route remains eligible; a
refresh or an ordinary action replacement does not run the startup sweep.
Unlike ddos-local, a cleanup failure refuses bridge initialization rather
than installing fresh rules over uncertain state. The anomaly-shape responder
does not yet carry this startup sweep.

<!-- source: internal/plugins/flowspec-firewall/engine.go -- clearStaleRules and runEngine -->
<!-- source: internal/plugins/flowspec-firewall/rfc8955_selected_integration_linux_test.go -- TestSelectedFlowSpecKernelPacketSemantics -->

<!-- source: internal/plugins/ddos/local/register.go -- clearStaleDropRule -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- shouldDeleteTable -->
<!-- source: test/plugin/ddos-local-stale-table-swept.ci -- the kernel readback -->

## The commit observers

A package that must act around every reconcile registers a
`firewall.CommitObserver` with `RegisterCommitObserver`, from the `init()` of
its own `register*.go`. `ApplyAll` runs every observer, in registration order,
just before `Backend.Apply`, and calls each `after` function they returned once
Apply has returned, with Apply's error, on success and on failure. A nil
`after` is allowed. The calls are deferred, so a backend that panics still
reaches every `after`, with an error naming the panic. A reconcile that returns
before Apply (no backend, an autoload failure, a verifier refusal) runs no
observer, so no `before` is left without its `after`. `ApplyTables`, `Reconcile`
and `FlushAllTables` take the same path (`applyPass`), so they reach the
observers too.

Observers run inside `reconcileMu`, the outermost firewall lock, so an observer
MUST NOT call back into the firewall package: `ApplyAll` would wait on itself.

The one observer today is the IKE engine's. Its ESP form fast path rewrites
bare ESP before netfilter, so it holds the fast path off while Ze's own commit
lands (`docs/guide/ipsec.md`). The registry is process-local like the table
registry, and the IKE engine runs inside the daemon only, so the daemon's
`ApplyAll` always reaches the dataplane of a running engine.

<!-- source: internal/component/firewall/commit_observer.go -- CommitObserver, RegisterCommitObserver, applyObserved -->
<!-- source: internal/component/firewall/registry.go -- ApplyAll -->
<!-- source: internal/component/ike/engine/register_firewall_observer.go -- holdESPFormFastPathForCommit -->
<!-- test: internal/component/firewall/commit_observer_test.go TestApplyAllRunsCommitObserversAroundApply -->

### Filter-input restore

The registry binds the interfaces of the replacement to their devices, as an
ordinary pass does, and the undo writes the devices of before. It verifies one
complete replacement from the candidate and the
saved IRR and sourced `policy address-group` records. It holds the normal writer through the nftables
result, active configuration selection and any compensation. Ordinary
registrations by unrelated owners remain queued for reconciliation after
settlement. A reconcile that finds the restore in its way answers
`ReconcileQueued` and calls no backend. The tables that `ApplyTables` brings are
registered then, unless the restore replaces the tables of that owner. They
[got no verdict](#tables-that-got-no-verdict), so the reconcile after the restore can take
them out again. The restore then reports, through
`NeedsReconcile`, that a reconcile is owed. When the candidate wins, the registry records the
restored tables as accepted. A flush during a restore is an error.
The backend replaces the tables and writes a generation to a
hookless receipt table in one netlink batch. The receipt also identifies the
tables in the previous and candidate rulesets. On restart, when the previous
config won, Ze matches the receipt against the interrupted restore's stored
identity and removes only candidate-only tables before plugins start. An
unrelated startup leaves that receipt and its tables alone.

After an acknowledgment is lost, the backend first waits for the submitting
worker. The kernel netlink receive callback completes the nftables batch
inline, so a fresh socket can then read the resulting generation in order.
If the worker is still running, or the generation cannot be confirmed, the
recovery owner keeps the same writer admission and commit observers. Their
completion runs only once the backend confirms the physical outcome.
Compensation uses that writer to replace the entire prior merge in its own
atomic batch.

Both candidate and rollback batches update tables holding surviving dynamic
sets in place through `applyTableInPlace`. Live entries and remaining timeouts
therefore survive restore and rollback.
<!-- source: internal/component/firewall/restore.go -- TableRestore, NeedsReconcile -->
<!-- source: internal/component/firewall/registry.go -- Reconcile, ReconcileResult -->
<!-- test: internal/component/firewall/reconcile_result_test.go TestReconcileAnswersQueuedDuringRestore -->
<!-- test: internal/component/firewall/late_refusal_test.go TestQueuedTablesRefusedAfterTheRestore, TestPutBackDuringARestoreOwesAReconcile -->
<!-- source: internal/component/firewall/sourced_restore.go -- buildRestoredFirewallTables -->
<!-- source: internal/plugins/addressgroup/live_restore.go -- registerRestore -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- PrepareTableRestore, nftRestorePlan.Select, stageNftRestoreBatchInPlace -->
<!-- test: internal/plugins/firewall/nft/restore_batch_linux_test.go TestNftRestoreSendsCompleteBatchWithOrderedRecovery -->

### Differential per-table apply

`backend.Apply` keeps `appliedTables` as a deep-cloned (`firewall.CloneTables`)
per-table record of the last confirmed ruleset and `PrepareTableRestore`'s
accepted selection. When a reconcile pass runs (for instance from an indirect
`FurtherWatchRoots` trigger or a dynamic `network { instance }` policy-route
update), any `ze_*` table already present in `conn.ListTables()` whose `(Name,
Family)` and structural `(Table).Equal` match `appliedTables[key]` is neither
deleted nor re-added, preserving its kernel handles, packet/byte counters, and
stateful set contents; if no table changed or dropped, no netlink batch is
flushed. Tables deleted out of band are absent from `ListTables()` and recreated
automatically, and `noteLostBatch` clears `appliedTables` after any unconfirmed
batch so the next apply reconciles cleanly.

`Table.Equal` also compares the devices of the interfaces that the table names
([the device of an interface](README.md#the-device-of-an-interface)). So a card with
another Linux name writes the tables that name it, and no other. The loss of a
flowtable device is no difference, because the kernel takes it out by itself. Its
return is one, so the running table is the receiver of `Equal`. Between two passes the
firewall engine makes the same comparison, and starts a pass when a device differs
([when a device changes](README.md#the-rules-are-loaded-again-when-a-device-changes)).
<!-- source: internal/component/firewall/equal.go -- Table.Equal -->
<!-- source: internal/component/firewall/binding.go -- bindingEqual -->
<!-- test: internal/component/firewall/binding_test.go TestTableEqualSeesTheBinding, TestRestoredTablesAreBound -->
<!-- source: internal/component/firewall/accessor.go -- CloneTables -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply, indexAppliedTablesByKey -->
<!-- source: internal/plugins/firewall/nft/lost_answer_linux.go -- backend.noteLostBatch -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- backend.PrepareTableRestore -->
<!-- test: internal/component/firewall/equal_test.go TestTableEqualAndClone -->
<!-- test: internal/plugins/firewall/nft/differential_apply_linux_test.go TestFirewallNFTPreservesUnchangedTopLevelTables -->

## The injector plugin, and why it exists

`fakeddos` emits a synthetic `AttackDetected`, waits, then emits
`AttackCleared`. It is the first and only test of the while-running withdraw
path: `removeMitigation` to `ApplyTables(owner, nil)` to the kernel delete. The copp
withdraw test exercises the shutdown flush path only, so the responder's
clear-while-running withdraw had never run against a real backend.
<!-- source: internal/test/plugins/fakeddos/fakeddos.go -- synthetic attack injector -->

**`events.Event.Emit` counts out-of-process subscribers only.** An in-process
subscriber is delivered to synchronously and is not counted, so `Emit` returns 0
after it has just run the handler. `fakeddos` first looped "emit until the count
is above zero", which never terminates. Never gate on the return count for
in-process delivery. `fakeddos` re-emits idempotently until the driver's trigger
file appears, and the driver creates that file only after it has seen the table.

**A test plugin cannot take an "unused" signal as a control channel.** Unhandled
means Go's default disposition applies, and for SIGUSR2 that terminates the
process. SIGUSR1 is already the reactor status dump, and the hub catches INT,
TERM and HUP only. Use a filesystem handshake: the daemon's working directory is
the per-test tmpfs directory, which is the same directory the driver reads
`daemon.pid` from, so a trigger file needs no path coordination.

**nft 1.1.1 renders a MASKED source-address match raw.** `ip saddr
192.0.2.0/24` becomes `@nh,96,32 & 0xffffff00 == 0xc0000200`. Only an unmasked
literal renders cooked. A version-robust `.ci` assertion matches either form.

## VRF conntrack zones (`ze_vrf_conntrack`) and `sdifname` lowering

When at least one named `network instance` is configured on the `kernel`
backend (`network-instance` declares `ConfigNeeds` pulling `firewall` even when
`firewall {}` and `system conntrack {}` are absent), the firewall engine
builds and reserves `table inet ze_vrf_conntrack` under owner `vrf-conntrack`
(`BuildVRFConntrackTables`). Each named instance gets an `ifname` set
`vrf_zone_<tableID>` holding its VRF master and the devices of its members,
matched in:

1. `prerouting` (`filter`, priority `-300`, policy `accept`): sets `ct original
   zone set <tableID>` so Pass 1 (member `iifname`) and Pass 2 (after
   `vrf_l3_rcv` invokes `nf_reset_ct`, VRF master `iifname`) both keep the
   original flow in the instance's 16-bit zone.
2. `output` (`filter`, priority `-300`, policy `accept`): sets `ct original zone
   set <tableID>` on `oifname` for locally originated instance traffic.
3. `postrouting` (`nat`, priority `105`, policy `accept`, empty): registers the
   `inet` NAT hook just after standard `srcnat` (`100`) so operator
   `masquerade`/`snat` chains run first while reply tuples kept in `zone 0`
   trigger kernel tuple reallocation instead of collision drops when two VRFs
   carry overlapping RFC1918 flows.

The nftables backend lowers `SetCtZone` to a 16-bit native-endian immediate
load plus `expr.Ct{Key: expr.CtKeyZONE, SourceRegister: true}` with 1-byte
`NFTA_CT_DIRECTION` (enabled by `google-nftables-ct-zone-direction.patch`).
Because `ze_vrf_conntrack` owns the `vrf-conntrack` registration inside the
firewall engine, `flush-on-shutdown` and reload withdrawal tear it down
uniformly when all named instances are removed or the daemon stops cleanly.

For post-L3MDEV `input-interface` and `network-instance` matches, `lower_linux.go`
never emits `meta iifkind != "vrf"` (kindless NICs and `lo` exit with
`NFT_BREAK`). Exact enslaved members use `meta iifkind == "vrf"` plus
`meta sdifname` (`nftMetaSDIFNAME = 34`); wildcard, `@interface-group`
(`MatchInSet{SetFieldInputIface}`), and mixed-hook chains expand into two
mutually exclusive twin rules (`meta iifname != { <VRF masters> }` + `meta iifname`
and `meta iifkind == "vrf"` + `meta sdifname`). `readback_linux.go` collapses
consecutive split rules by `Rule.UserData` (`isConsecutiveSplitTerm`) and
`collectChainCounters` deduplicates `_ze_dyn_` helper jump targets so drift
checks stay clean and each packet counts once.
<!-- source: internal/component/firewall/conntrack_zones.go -- BuildVRFConntrackTables, vrfConntrackOwner, vrfConntrackTableName -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- nftMetaSDIFNAME, lowerInputNetworkInstance, lowerOutputNetworkInstance, lowerInputInterfaceBranches, lowerSetCtZone -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- collectChainCounters -->
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- raiseTableChains, isConsecutiveSplitTerm -->
<!-- test: internal/plugins/firewall/nft/network_instance_integration_linux_test.go -- TestNetworkInstanceFirewallEndToEndNetNS, TestVRFConntrackZonesCollisionNetNS -->
