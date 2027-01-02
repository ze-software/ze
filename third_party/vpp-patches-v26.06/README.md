# Patched VPP v26.06

This directory owns the retained diffs and reproducible build recipes of Ze's
patched VPP **v26.06** builds (the deployment run image `./le test deployment vpp`,
the PPPoE mechanism lab image, and API binding generation). No copy of the VPP
source tree is kept in Ze.

The base is FD.io VPP **v26.06**, commit
`c3200b88dc46bd380f00a49ca3392a102cc1980b`, the release the deployment run
measured before patch 0106 (as the upstream image `ligato/vpp-base:26.06-release`).
The Dockerfiles verify the SHA256 of that commit's codeload archive before
extraction, then apply the root `*.patch` files in lexical order, followed by
the `ze/*.patch` files in lexical order, all with zero fuzz.
`LICENSE` is copied verbatim from that VPP source commit and
installed in the image at `/usr/share/doc/vpp/LICENSE`. The VyOS patches retain
their upstream copyright and attribution (`vyos/vyos-vpp-patches`, commit
`9c48583794af21d9aca5406e5473a805d7904bd1`), adapted where needed to v26.06.
Ze's patches are released under that licence, Apache-2.0, so upstream can take
them.

| Patch | Purpose |
|-------|---------|
| 0013 | Per-access-interface control mapping and address-independent session creation |
| 0014 | Punt IPv6 router solicitations, router advertisements and DHCPv6 to the control plane |
| 0018 | Register `policer-input` on `device-input`, `ip4-multicast`, and `ip6-multicast` in `src/plugins/policer/policer_node.c` alongside v26.06's existing `ip4-unicast` and `ip6-unicast` arcs |
| 0025 | Remove the incorrect blanket PPPoE feature from the control interface |
| 0031 | Dump the control/data interface bindings |
| 0098 (Ze) | Provide seeded scalar CRC32C helpers for native targets without a CRC ISA, with a standalone `test_crc32c_scalar` C regression |
| 0099 (Ze) | Validate logical Ethernet/VLAN/PPPoE and IPv6 control lengths before classification or tracing (`pppoe_frame_parse`) |
| 0106 (Ze) | Judge unprotected inbound traffic against the interface's SPD, and pass what a policy-mode SA decrypted on a buffer mark |
| 0107 (Ze) | Never ask a DPDK driver for an MTU above its maximum, and log a refused device configuration. The image built here does not compile it (below) |
| 0108 (Ze) | Keep addresses, neighbors and routes when linux-cp cannot read the complete kernel state again, and repeat the read |
| 0109 (Ze) | Match protocol and L4 ports on inbound BYPASS and DISCARD entries in priority order, classify RFC 3948 UDP 4500 packets, and exclude BYPASS/DISCARD from `ipsec4_in_spd_hash_tbl` |
| 0110 (Ze) | Update the outer IPv4 header checksum with `outer->flags_and_fragment_offset` (not `outer->tos`) in `tunnel_encap_fixup_4o4_w_chksum` when copying the DF bit |
| 0111 (Ze) | Skip IPv6 DAD NS transmission on non-Ethernet interfaces (`src/vnet/ip6-nd/ip6_dad.c`), preventing `adj_l2_midchain_node_fn` SIGSEGV on L3 tunnels |
| 0112 (Ze) | Route WireGuard handshake/keepalive control packets via `peer->table_id` (`src/plugins/wireguard/wireguard_send.c`) when the underlay lives in a non-zero FIB table |
| 0113 (Ze) | Redirect IPv4 punted packets (such as Router Alert IP-option frames) from LCP host TAPs to their paired physical interface (`src/plugins/linux-cp/lcp_interface.c`) |
| 0114 (Ze) | Mark read-only FIB query API handlers (`ip_table_dump`, `ip_route_dump`, `ip_route_v2_dump`, `ip_route_lookup`, `ip_route_lookup_v2`, `mpls_route_dump`, `fib_source_dump`) MP-safe so dumps and exact lookups do not acquire the worker barrier or stop packet forwarding |
| `ze/0100` (Ze) | Add a lab-only regression of control binding validation (`test pppoe cp-binding`), leaving the binding producer unchanged |
| `ze/0101` (Ze) | Validate control binding software indices and refuse deletion unless both mappings identify the exact pair |
| `ze/0102` (Ze) | Exercise the three receive lanes and control dispatch through the native graph (`test pppoe receive-bounds`) |
| `ze/0103` (Ze) | Add native process/resource tokens and guard session, CP, interface, route, gate and policer mutations (`test pppoe ownership`); adapted for v26.06 `policer_plugin.so` symbol resolution (`vlib_get_plugin_symbol`) and `policer_input` RX arcs (`ip4-unicast`/`ip6-unicast`) |
| `ze/0104` (Ze) | Number `pppoe_session_dump` replies from the plugin's message ID base, which upstream omits, so a client can decode them |
| `ze/0105` (Ze) | Take a session's source MAC from its port's hardware, so a session on a VLAN sub-interface does not send from `00:00:00:00:00:00` |
| `proof/missing-frame-metadata.diff` | Counterfactual mutation removing `pppoe_frame_parse`'s output assignment (applied only when `VPP_PROOF_VARIANT=missing-frame-metadata`) |

## What 0106 changes

VPP's `ipsec4-input-feature` and `ipsec6-input-feature` look a packet up in the
SPD only when it is ESP, AH or UDP to port 500 or 4500; every other packet is
forwarded whatever entry its selectors match. The run of 2026-11-20 measured
it: cleartext matching an inbound PROTECT, DISCARD and BYPASS entry was
forwarded each time, counted `IPSec policy not matched` 1
(`docs/architecture/testing/interop.md`, "Real VPP cleartext proof").

RFC 4301 Section 5.2 step 3b: "If there is a match and the packet is to be
discarded or bypassed, do so."

The input node cannot look every packet up, because in policy mode the packet
`esp4-decrypt` yields re-enters `ip4-input-no-checksum` on the interface the
ESP arrived on, with its RX interface unchanged, and its selectors match the
PROTECT entry that decrypted it. So:

| File | Change |
|------|--------|
| `src/vnet/buffer.h` | New vnet buffer flag `VNET_BUFFER_F_IPSEC_DECRYPTED`, the first free bit (19); the `AVAIL` bits renumbered as the header asks |
| `src/vnet/ipsec/esp_decrypt.c` | `esp_decrypt_post_crypto`, the one post-decrypt step of the sync, async and chained-buffer paths, sets the flag when a policy-mode (`!is_tun`) packet goes to `ip4-input-no-checksum` or `ip6-input`, tunnel and transport mode |
| `src/vnet/ipsec/ah_decrypt.c` | The same mark on the AH packet handed back to IP input |
| `src/vnet/ipsec/ipsec_input.c` | Both input nodes read and clear the flag on every packet. A marked packet passes and counts `IPSec decrypted packet`. An unmarked packet that is not ESP, AH or IKE is matched over the BYPASS and DISCARD entries and the PROTECT entries' selectors (addresses, protocol, ports), highest priority first: BYPASS passes it (`IPSec policy bypass`), DISCARD drops it (`IPSec policy discard`), PROTECT drops it (`IPSec cleartext matched protect`), no match passes it as before |

On equal priority DISCARD wins over PROTECT and PROTECT over BYPASS, so a tie
never passes traffic. A packet whose ports cannot be read (a non-initial IPv4
fragment, a transport header outside the first buffer) matches only an entry
whose port ranges are whole.

Not covered by the patch:

| Path | Why |
|------|-----|
| A fast-path SPD (`ipv4-inbound-spd-fast-path`, `ipv6-inbound-spd-fast-path`) | Its entries are kept out of `spd->policies`, so the lookup finds none and the SPD passes cleartext as before. Ze's VPP configuration does not enable it |
| IPv6 extension headers | Not walked: a packet with one is matched with the extension header as its protocol and no ports, as VPP's ESP lookup also reads `ip6->protocol` alone |
| Tunnel-protect (route-mode) SAs | Not marked: their packets arrive on the tunnel interface, and Ze uses policy mode |
| A decrypted packet whose inner header ends on another arc (multicast) | The mark is cleared only by the unicast input features; it is read by nothing else |
| RFC 4301 Section 5.2 step 4, the inner-selector check after decryption | Not added: a marked packet passes on the mark |

## What 0107 changes

`dpdk_device_setup` (`src/plugins/dpdk/device/common.c`) asks a driver for an
MTU of up to 8996 without reading the driver's `max_mtu`. DPDK refuses an MTU
above that maximum, VPP drops the error, and the interface never starts. A
virtio NIC whose host sets an MTU of 1500 is such a device.

With the patch the driver and the interface both get `max_mtu` in that case, and
the VPP log says so. A refused `rte_eth_dev_configure` is logged with the name of
the interface. A NIC that starts without the patch keeps its MTU, even where the
MTU of the interface is a few octets above `max_mtu`.

**The image built here has no dpdk plugin**: the Dockerfile installs no DPDK, and
VPP then leaves the plugin out. Building this image proves that 0107 applies,
and not that it compiles or works. That needs a VPP built with its DPDK.

The failure and fix were verified live via `./le test qemu vpp-deferred proof patch-0107`
on `x86_64` QEMU (`virtio-net-pci` `host_mtu=1500` over `vfio-pci` and emulated
IOMMU): the `without-0107` counterfactual bundle (`VPP_PROOF_VARIANT=without-0107`
in `Dockerfile.bundle`) failed `>1500` MTU setup without driver-max-MTU limiting or
a configure-error log (RED), while the `baseline` bundle limited MTU to `1500`
and logged `MTU limited to 1500` (GREEN).

## What 0108 changes

After an overflow of its netlink socket, linux-cp dumps the links, addresses,
neighbors and routes of the kernel, and removes from VPP what a dump did not
contain. Upstream does that even when the dump failed, so live entries leave VPP
(`nl_route_process`, `src/plugins/linux-cp/lcp_nl.c`).

With the patch, nothing is removed for a dump that failed. A receive error, an
early end, an error in `NLMSG_DONE`, `NLM_F_DUMP_INTR`, and a dump socket that
could not be opened in the right namespace all count as a failure.

| After a failed dump | Behavior |
|---------------------|----------|
| Next attempt | After 2 seconds, then twice as long after each failure, up to 60 seconds. It never gives up |
| Until then | VPP follows kernel notifications again, so a failure that lasts does not freeze its routes |
| Cost | An entry whose deletion was lost, in the overflow or during an attempt, stays in VPP until a complete dump |
| Log | The cause, the number of failures in a row, the time to the next attempt, and that VPP can hold entries the kernel deleted |
| Marks | The marks on addresses and neighbors are cleared (`src/plugins/linux-cp/lcp_router.c`), because VPP does not use a marked address as a source |

The failure and fix were verified live via `./le test qemu vpp-deferred proof patch-0108`
in Linux Docker `linux-nl` containers during multi-batch `RTM_GETADDR` resyncs
interrupted by `NLM_F_DUMP_INTR`: the `without-0108` deployment image
(`VPP_PROOF_VARIANT=without-0108` in `Dockerfile`) swept `56/2750` live sentinel
addresses without logging a kernel sync failure (RED), while the `baseline` image
logged `"Synchronization with the kernel failed"`, retained all `2750/2750` live
sentinel addresses, and logged `"Synchronization complete after 1 failed attempts"`
(GREEN).

## What 0109 changes

Upstream VPP's `ipsec_input_policy_match` and `ipsec6_input_policy_match`
(`src/vnet/ipsec/ipsec_input.c`) match inbound BYPASS and DISCARD entries by
address ranges alone, ignoring protocol and L4 ports, and evaluate BYPASS
before DISCARD regardless of priority. `ipsec4_in_spd_hash_tbl` keys only on
`(sa, da, policy_type)` without protocol, ports, or SPI, and
`ipsec6_input_node` never consults BYPASS or DISCARD for AH. Because Ze's SPD
installs explicit UDP 500 and 4500 IKE BYPASS entries for the local tunnel
endpoint, SA-less ESP and AH packets addressed to Ze match those IKE BYPASS
entries and pass out of `ipsec4/6-input-feature` (`IPSec policy bypass`)
instead of being discarded (RFC 4301 Section 5.2).

| Area | Change in `src/vnet/ipsec/ipsec_input.c` |
|------|------------------------------------------|
| Inbound BYPASS/DISCARD L4 match | `ipsec_input_policy_match` and `ipsec6_input_policy_match` call `ipsec_input_policy_l4_match`, comparing protocol and L4 port ranges when `ports_known` is set and requiring full `0..65535` port ranges when `ports_known` is clear |
| Priority order | ESP, AH, and IKE evaluate BYPASS and DISCARD by priority (`ipsec_input_cleartext_verdict(NULL, bypass, discard)`): higher priority wins and DISCARD wins ties, matching 0106. Transit ESP and AH match operator BYPASS/DISCARD (protocol ESP/AH or ANY) in priority order, with IPv6 AH parity (`ipsec6_ah_packet_process`) |
| RFC 3948 / RFC 7296 §2.23 UDP 4500 classification | Both `ipsec4_input_node` and `ipsec6_input_node` classify UDP 500/4500 via `ipsec_input_classify_udp` with buffer bounds checked before every read: UDP 500, UDP 4500 length 9 payload `0xff` (NAT-T keepalive), and UDP 4500 length >= 12 with zero 4-byte non-ESP marker classify as UDP (`ports_known = 1`, matching IKE BYPASS/DISCARD regardless of UDP checksum); UDP 4500 length >= 12 with non-zero 4-byte SPI classifies as `IP_PROTOCOL_IPSEC_ESP` (`ports_known = 0`, never matching UDP 4500 IKE BYPASS); short or truncated UDP 500/4500 packets drop without out-of-bounds reads |
| Flow cache exclusion | Inbound BYPASS and DISCARD lookups skip `ipsec4_in_spd_hash_tbl` so L4 protocol and port matching is never bypassed by an address-only cache hit |
| Decrypted mark and IPv6 counters | `VNET_BUFFER_F_IPSEC_DECRYPTED` passes before protocol dispatch in both input nodes, and `ipsec6_input_node` counts all received packets and unmatched drops under `IPSEC_INPUT_ERROR_RX_PKTS` and `IPSEC_INPUT_ERROR_RX_POLICY_NO_MATCH` to match `ipsec4_input_node` |

Not covered by the patch: fast-path SPDs (`ipv4-inbound-spd-fast-path`,
`ipv6-inbound-spd-fast-path`, `single_rule_in_match_5tuple` in
`src/vnet/ipsec/ipsec_spd_fp_lookup.h`) remain unsupported and unconfigured by
Ze.

## What 0110 changes

`tunnel_encap_fixup_4o4_w_chksum` (`src/vnet/tunnel/tunnel_dp.h`), called by
`esp4-encrypt` on IPv4-in-IPv4 tunnel-mode SAs with
`TUNNEL_ENCAP_DECAP_FLAG_ENCAP_COPY_DF` set (RFC 4301 Section 8.1 `df-bit copy`,
Ze's default), sets the DF bit on `outer->flags_and_fragment_offset` and then
calls `ip_csum_update` with `outer->tos` instead of
`outer->flags_and_fragment_offset` as the new value. Because `outer->tos` is
zero for CS0 traffic, the outer IPv4 header checksum is never updated for the
added DF bit, and receiving IPv4 stacks (such as Linux `ip_rcv_core`, counted
under `/proc/net/snmp` `Ip: InHdrErrors`) drop every encrypted packet whose
inner IPv4 header carried DF=1.

With the patch, `ip_csum_update` receives `outer->flags_and_fragment_offset` as
the new value so the outer IPv4 header checksum stays valid when DF is copied.

## What 0111 changes

`create_dad_ns_buffer` and `send_dad_ns` (`src/vnet/ip6-nd/ip6_dad.c`) assume
every interface is Ethernet: `create_dad_ns_buffer` calls
`ethernet_build_rewrite` and `send_dad_ns` enqueues the buffer directly to
`hi->output_node_index` without populating `vnet_buffer(b)->ip.adj_index[VLIB_TX]`.
When `ip6_dad` is enabled and an IPv6 address (including Linux's auto-configured
`fe80::` link-local synced across an LCP TUN pair) is added to a non-Ethernet L3
tunnel such as `gre0`, `adj_l2_midchain_node_fn` reads `ADJ_INDEX_INVALID` (`~0`)
and crashes with `SIGSEGV`.

With the patch, `ip6_dad_start` checks `ethernet_get_interface` on the super
hardware interface and skips DAD on non-Ethernet interfaces, emitting
`IP6_DAD_STATE_PREFERRED` immediately; `send_dad_ns` repeats the check as
defense in depth. Ethernet and TAP interfaces retain full RFC 4862 DAD.

## What 0112 changes

`wg_send_handshake`, `wg_send_keepalive`, and `wg_send_handshake_response`
(`src/plugins/wireguard/wireguard_send.c`) call `ip46_enqueue_packet` to
dispatch WireGuard control packets to `ip4-lookup` / `ip6-lookup` without
setting `vnet_buffer(b0)->sw_if_index[VLIB_TX]`. When a WireGuard peer's
underlay endpoint lives in a non-zero VPP table (`peer->table_id != 0`, such as
`fib.vpp.table-id 7`), VPP always looks up the control packet in default table
`0` instead of `peer->table_id` and drops every handshake.

With the patch, `ip46_enqueue_packet` resolves `fib_index` via
`fib_table_find` for `peer->table_id` (`0` for cookie packets), frees the
buffer if that table does not exist, and sets
`vnet_buffer(b0)->sw_if_index[VLIB_TX] = fib_index` before enqueueing.

## What 0113 changes

`lcp_itf_pair_add` (`src/plugins/linux-cp/lcp_interface.c`) attaches
`linux-cp-xc-ip4` on the `ip4-unicast` feature arc of each LCP host TAP and
registers `ip4_punt_redirect_add_paths` only for `phy -> host`
(`lip->lip_phy_sw_if_index`). Any IPv4 packet carrying IP options (`ihl != 5`,
such as RFC 2205 / RFC 3209 RSVP `PATH` and `PathTear` messages with the Router
Alert option `0x94`) transmitted from Linux onto an LCP TAP is diverted by
`ip4-input` to `ip4-options` -> `ip4-punt` before `ip4-unicast` and is dropped
instead of reaching `phy`.

With the patch, when `lip->lip_host_type == LCP_ITF_HOST_TAP`,
`lcp_itf_pair_add` also registers `ip4_punt_redirect_add_paths` for
`lip->lip_host_sw_if_index` redirecting to `lip->lip_phy_sw_if_index` with
`FIB_ROUTE_PATH_DVR`, and `lcp_itf_pair_del` removes it with
`ip4_punt_redirect_del (lip->lip_host_sw_if_index)`.

## What 0114 changes

In upstream VPP v26.06, the seven read-only FIB query API handlers
(`ip_table_dump`, `ip_route_dump`, `ip_route_v2_dump`, `ip_route_lookup`,
`ip_route_lookup_v2` in `src/vnet/ip/ip_api.c`; `mpls_route_dump` in
`src/vnet/mpls/mpls_api.c`; `fib_source_dump` in `src/vnet/fib/fib_api.c`)
omit `vl_api_set_msg_thread_safe (..., 1)`. Because VPP's binary API dispatches
any handler without `is_mp_safe = 1` inside `vlib_worker_thread_barrier_sync`,
every `fib-vpp` drift check, startup stale sweep, and `fib-vpp-linux-routes`
doctor check stops all worker threads from forwarding packets for the entire
dump (~4.5 seconds at 1,000,000 IPv4 routes).

Every FIB write executes exclusively on main thread 0 (`fib_entry_alloc` asserts
`vm->thread_index == 0`), VPP binary API handlers run serialized on thread 0
alongside `ip_route_add_del_v2` (already marked MP-safe upstream), and forwarding
workers only read lockless mtrie/DPO structures. With this patch, all seven
read-only FIB query handlers call `vl_api_set_msg_thread_safe (..., 1)`.

Live worker-thread packet-forwarding verification (`TestVPPDriftDoesNotStopForwarding`
in `internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go`, VPP
v26.06 with worker thread `vpp_wk_0`, 150,000 `ze-fib-vpp` routes and 60,000
`lcp-rt` routes, 10 ms continuous ICMP `ping -D`):

| Image | `fib-vpp` drift | `fib-vpp-linux-routes` | Outcome |
|-------|-----------------|------------------------|---------|
| Unpatched (`2026-12-28`) | `took=603.7ms`, `max_gap=588.5ms`, `max_rtt=588ms` | `took=362.1ms`, `replies_during=0`, `max_gap=362.1ms` | RED (worker barrier paused forwarding across both dumps) |
| Patched `0114` (`2027-01-02`) | `took=554.9ms`, `replies_during=50`, `max_gap=12.0ms`, `max_rtt=557µs` | `took=250.6ms`, `replies_during=23`, `max_gap=11.0ms`, `max_rtt=564µs` | GREEN (0% loss across 101 pings, overall `max_rtt=1.53ms`) |

Caveats that remain unchanged by `0114`: on single-threaded VPP (`workers 0`),
main thread 0 also forwards packets so a large dump shares CPU with forwarding;
on multi-worker VPP, main thread 0 still runs one binary API handler at a time
while streaming a full table (~4.5 s at 1,000,000 routes).

## Building and using it

`Dockerfile` compiles the pinned v26.06 source with the root `*.patch` layer,
enables `-DVPP_PPPOE_FRAME_TESTS=ON` and `-DVPP_BUILD_NATIVE_ONLY=ON`, checks
that `build/bin/test_crc32c_scalar` exits zero with exact output
`VPP CRC32C scalar helpers: 29 cases passed`, then applies `ze/*.patch` and
incrementally rebuilds. `ARG VPP_PLUGINS=""` restricts built plugins when set
(for example `af_packet,linux_cp,policer,pppoe`); when empty, CMake builds
every plugin the installed libraries allow. `ARG VPP_PROOF_VARIANT=baseline` selects `baseline`, `missing-frame-metadata`
(which applies `proof/missing-frame-metadata.diff`, checks the `MUTATION-APPLIED`
marker, and rebuilds), or `without-0108` (which reverses `0108`, verifies its
resync-failure log is absent, and rebuilds `ze-vpp-deployment:without-0108`), and
writes `/usr/share/doc/vpp/proof-variant`.

`Dockerfile.api` applies the same two baseline patch layers (`*.patch` then
`ze/*.patch`, excluding `proof/`) to the pinned source without compiling C and
runs `src/tools/vppapigen/vppapigen.py` to emit JSON for `pppoe`, `feature`,
`interface_types`, `ethernet_types`, `ip_types`, and `memclnt`.

Run `./le build vpp deployment`. It builds the image as `ze-vpp-deployment`
and keeps it in `le`'s persistent image cache, keyed by the Dockerfile, this
directory and the build host's CPU, because `VPP_BUILD_NATIVE_ONLY=ON` compiles
for that CPU. `./le test deployment vpp` loads that cache entry and never builds
the image: on a cold cache it refuses and names `./le build vpp deployment`. A
run started with `ZE_VPP_DOCKER_IMAGE` set to another image pulls that one
instead. The image runs on the architecture it was built on, so on an arm64
host the run also needs `ZE_VPP_DOCKER_PLATFORM=linux/arm64` and
`ZE_VPP_DOCKER_GOARCH=arm64`.
<!-- source: internal/le/build/vpp/deployment.go -- deploymentImageRecipe, buildDeploymentImage -->
<!-- source: internal/le/test/deployment/vppiface.go -- readyImage -->

## Product bundle (`Dockerfile.bundle`)

`Dockerfile.bundle` builds the self-contained, portable VPP v26.06 + DPDK 26.03
archive cached by `./le build vpp bundle` and declared in
[`bundle-plugins.txt`](bundle-plugins.txt) (all 18 plugins Ze configures:
`acl`, `af_packet`, `dpdk`, `gre`, `lacp`, `linux_cp`, `linux_nl`, `nat`,
`osi`, `policer`, `ppp`, `pppoe`, `sflow`, `tap`, `urpf`, `vrrp`, `vxlan`,
`wireguard`).
Unlike `Dockerfile` (which compiles natively for the build host and skips DPDK),
`Dockerfile.bundle` builds external DPDK 26.03 with `DPDK_MACHINE=generic` and
VPP with `-DVPP_BUILD_NATIVE_ONLY=OFF` (so `dpdk_plugin.so` compiles patch
`0107` and runs on any 64-bit CPU of that architecture). It bundles `bin/vpp`,
transitive system libraries resolved via `ldd`, the GNU dynamic loader
(`lib/ld-linux-x86-64.so.2 --argv0`, or the host-arch equivalent), the 18
plugins, `vpp_crypto_engines/`, `vpp_drivers/`, licence texts under `licences/`,
and `manifest.json`, packed deterministically into `vpp-bundle.tar.zst` (`17.74 MB` /
`17,735,138` B packed, `87,383,989` B unpacked on `linux/amd64`; `without-0107`
counterfactual builds via `ARG VPP_PROOF_VARIANT=without-0107` into a separate
cache archive `vpp-bundle-without-0107.tar.zst`, without a
leading `./` root tar entry so gokrazy's `extractArchive` merges cleanly, no
hard links and no empty files).

Every bundled binary component's licence and distribution clause (reviewed against
`licences/` and Ubuntu 24.04 package copyright notices before shipping):

| Component | Licence | Source archive | Distribution clause relied on |
|-----------|---------|----------------|-------------------------------|
| `vpp` (and Ze's patches `0098`–`0114`, `ze/0100`–`0105`, `vpp_plugins`, `vpp_crypto_engines`, `vpp_drivers`) | `Apache-2.0` | Not required | Apache-2.0 §4(a),(c): redistribute binary object form with a copy of the Licence (`licences/vpp-LICENSE`) and retain existing notices |
| `dpdk` (`libdpdk.a` linked into `dpdk_plugin.so`) | `BSD-3-Clause` | Not required | BSD-3-Clause clauses 1–3: redistribute binaries reproducing copyright notice, conditions, and disclaimer (`licences/dpdk-LICENSE`) |
| `libc6` (`libc.so.6`, `libm.so.6`, `ld-linux-x86-64.so.2`) | `LGPL-2.1-or-later` | `sources/glibc_*.orig.tar.xz` (+ `.debian.tar.xz`, `.dsc`) | LGPL-2.1 §4 / §6(a): binary redistribution accompanied by copyright notice (`licences/libc6-copyright`) and the complete corresponding machine-readable source code as release assets |
| `libnl-3-200`, `libnl-route-3-200` (`libnl-3.so.200`, `libnl-route-3.so.200`) | `LGPL-2.1-only` | `sources/libnl3_*.orig.tar.gz` (+ `.debian.tar.xz`, `.dsc`) | LGPL-2.1 §4 / §6(a): binary shared-library redistribution with notice (`licences/libnl-3-200-copyright`, `licences/libnl-route-3-200-copyright`) and complete corresponding source archives |
| `libnuma1` (`libnuma.so.1`) | `LGPL-2.1-only` | `sources/numactl_*.orig.tar.gz` (+ `.debian.tar.xz`, `.dsc`) | LGPL-2.1 §4 / §6(a): `libnuma` shared library is licensed under LGPL v2.1 (GPL applies only to `numactl` CLI binaries, not bundled); shipped with notice (`licences/libnuma1-copyright`) and complete source archive |
| `liblzma5` (`liblzma.so.5`) | `0BSD` (public domain) | Not required | XZ Utils copyright: `liblzma` library is public-domain / 0BSD (GNU LGPL/GPL applies only to optional CLI tools not bundled); notice retained (`licences/liblzma5-copyright`) |
| `libssl3t64` (`libcrypto.so.3`) | `Apache-2.0` | Not required | OpenSSL 3.0 Apache-2.0 §4: redistribute with licence notice (`licences/libssl3t64-copyright`) |
| `libunwind8` (`libunwind.so.8`) | `MIT` (Expat) | Not required | Expat/MIT permission notice: redistribute binaries accompanied by copyright and permission notice (`licences/libunwind8-copyright`) |

Any unknown runtime shared-library package encountered by `ldd` fails the build
rather than guessing a licence.
<!-- source: third_party/vpp-patches-v26.06/Dockerfile.bundle -- KNOWN_PKG_LICENCES, bundle-plugins.txt -->
<!-- source: internal/le/build/vpp/bundle.go -- buildBundle -->
