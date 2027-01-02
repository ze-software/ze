# Child SA and the dataplane abstraction

After IKE_AUTH completes, the engine creates ESP Child SAs, installs them in the
kernel or in VPP, monitors liveness with dead peer detection, and rekeys before
expiry. The dataplane is an interface so the same engine drives Linux XFRM and
VPP.

<!-- source: internal/component/ike/dataplane/dataplane.go -- Dataplane, SAParams, SPParams, SASelector -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- XFRM kernel backend -->
<!-- source: internal/component/ike/dataplane/vpp.go -- VPP backend -->
<!-- source: internal/component/ike/engine/child.go -- createFirstChildSA, installChildSA, removeChildSA -->
<!-- source: internal/component/ike/engine/established.go -- maintainSA, cleanupChild -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Each IKEv2 TS payload has a one-octet count and carries one or more selectors (1 to 255). A packet matches one selector on each side, allowing every combination of TSi and TSr. | standards/rfc/full/rfc7296.txt Section 3.13 | verified: read the count, list definition and four-combination example on pages 106 and 107. | 2026-12-12 |
| In strongSwan 6.1.0 tunnel mode, charon proposes the configured selector list on each side. For an incoming list it intersects every configured selector with every supplied selector and removes duplicates. Two disjoint matching subnets can therefore survive on the same side of one Child SA. | test/interop-ipsec/Dockerfile.strongswan, https://github.com/strongswan/strongswan 6.1.0 src/libcharon/sa/ikev2/tasks/child_create.c narrow_and_check_ts, https://github.com/strongswan/strongswan 6.1.0 src/libcharon/config/child_cfg.c child_cfg_select_ts, https://github.com/strongswan/strongswan 6.1.0 src/libstrongswan/selectors/traffic_selector_list.c select_, https://github.com/strongswan/strongswan 6.1.0 src/libcharon/encoding/payloads/ts_payload.c ts_payload_create_from_traffic_selectors | verified: read the lab version and traced both roles through selector selection and payload construction at b43f6bfeed34b4afc8a7eb0c0de38e6e70177847 | 2026-12-12 |
| On Linux `7.3.0-ze`, chained `nftables` set lookups (`inet` 8×9 interval sets) + `XFRMA_MARK` fails exact equivalence for local IPsec SPD policies on three independent kernel behaviors: (a) on IPv6 local OUT under `unmatched discard` (prio `0xffffffff`) or an overlapping unmarked OUT `BLOCK` (prio `500`), Linux's initial route+XFRM lookup hits `BLOCK` (`-EPERM`, `XfrmOutPolBlock+1`) before `NF_INET_LOCAL_OUT` (`type route hook output priority -150`) runs (`nft_mark_pkts=0`), so a higher-priority marked `BYPASS` (prio `100`) never runs; (b) on IPv4 local OUT under `unmatched allow`, a marked `DISCARD` (prio `100`) fails to drop the packet even though `output` marks it (`nft_mark_pkts=1`, `writeErr=nil`, `received=true`); (c) on inbound (IN) and forwarded transit (FWD/OUT), `policyroute`'s `inet ze_pr` executes full-32-bit `meta mark set 0x50001` (`Mask 0xFFFFFFFF`), clobbering the XFRM mark and causing catch-all `BLOCK` drops in both directions (`XfrmInPolBlock+1` IN, `+2` FWD). Flat XFRM pair projection passes every equivalence check (IPv4 and IPv6 local OUT+IN under `unmatched discard`, bidirectional forwarded transit, local OUT priority interleaving prio 100 bypass over prio 500 discard, ICMP type/code masks `type=8/0xffff code=0/0xffff`, partial-install rollback of 50/72 pairs in 2.34 ms with 0 errors) at measured kernel timings: 8×9 (72 pairs, 288 policies) install 3.82 ms / list 0.44 ms / remove 3.66 ms; 16×16 `invert yes` (256 pairs, 1,024 policies) install 13.94 ms / list 6.23 ms / remove 15.51 ms; 32×32 (1,024 pairs, 4,096 policies) install 60.27 ms / list 8.74 ms / remove 113.41 ms. | internal/component/ike/dataplane/xfrm_linux.go, internal/plugins/policyroute/translate.go, internal/test/userns/userns_linux.go | verified: executed live Linux `7.3.0-ze` network-namespace XFRM + nftables spike covering local OUT/IN, transit FWD, priority interleaving, `policyroute` mark contention, ICMP masks, rollback and scale benchmarks (2026-12-14). | 2026-12-14 |
| When no Linux XFRM policy matches a packet, the default policy of the network namespace decides, and a new namespace accepts in all three directions (IN, FWD, OUT). The packet then keeps the route it had, with no transform, so traffic meant for a tunnel leaves in clear when no policy matches it. Ze changes the FWD default only, and only while its IPsec engine runs. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_net_init xfrm_bundle_lookup xfrm_lookup_with_ifid __xfrm_policy_check __xfrm_route_forward, https://github.com/torvalds/linux v7.3 include/net/xfrm.h __xfrm_check_nopolicy xfrm_route_forward, internal/component/ike/dataplane/xfrm_forward_default_linux.go, internal/component/ike/engine/unmatched.go | verified: read these kernel functions whole in the Linux v7.3 source, the Ze forward-default file whole, and the install and removal of the final entries in unmatched.go. Not run | 2026-12-23 |
| When the default XFRM policy of a direction is block, the output lookup answers `EPERM` for a packet no policy matches (except toward a loopback device), and the forward check drops it. A forwarded packet meets both the FWD and the OUT default. When the default is accept, a forwarded ICMP error is looked up once more by the header it quotes, and a decapsulated tunnel-mode packet that no policy matches is still dropped, unless its state uses crypto offload. Ze sets the FWD default to block for `vpn ipsec unmatched discard` and to accept for `bypass`, installs final entries for IN and OUT instead, and restores the FWD value it found once the engine stops and its final entries are removed. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_net_init xfrm_policy_lookup xfrm_policy_lookup_bytype xfrm_bundle_lookup xfrm_lookup_with_ifid xfrm_lookup xfrm_lookup_route __xfrm_policy_check __xfrm_route_forward xfrm_in_fwd_icmp xfrm_out_fwd_icmp, https://github.com/torvalds/linux v7.3 include/net/xfrm.h __xfrm_check_nopolicy __xfrm_policy_check2 xfrm_route_forward, https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_user.c xfrm_set_default, https://github.com/torvalds/linux v7.3 net/ipv4/ip_forward.c ip_forward, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_output.c ip6_forward, internal/component/ike/dataplane/xfrm_forward_default_linux.go, internal/component/ike/engine/unmatched.go | verified: read these kernel functions whole in the Linux v7.3 source, the Ze forward-default file whole, and the install and removal of the final entries in unmatched.go. Not run | 2026-12-23 |
| In upstream VPP v26.06, `ipsec4-input-feature` and `ipsec6-input-feature` inspect only ESP, AH, and UDP ports 500 and 4500, forwarding every other cleartext packet unjudged; policy-mode `esp_decrypt.c` re-injects decrypted inner packets onto `ip4-unicast` with the WAN RX `sw_if_index` unchanged and no decrypted buffer flag. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_input.c ipsec4_input_node ipsec6_input_node, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/esp_decrypt.c, internal/le/test/deployment/vppevidencecleartext.go | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and measured live on `ligato/vpp-base:26.06-release` by `TestVPPRealCleartextProbe` (`aba3cec65b`, `584dd88aa0`) | 2026-12-26 |
| In upstream VPP v26.06, `ipsec_input_policy_match` and `ipsec6_input_policy_match` ignore protocol and L4 ports on inbound BYPASS and DISCARD entries and evaluate BYPASS before DISCARD regardless of priority; `ipsec4_in_spd_hash_tbl` keys only on `(sa, da, policy_type)` without protocol, ports, or SPI; and fast-path `single_rule_in_match_5tuple` omits protocol and ports. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_input.c ipsec_input_policy_match ipsec6_input_policy_match ipsec_esp_packet_process ipsec_ah_packet_process, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd_fp_lookup.h single_rule_in_match_5tuple | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`; byte-identical across working checkout | 2026-12-26 |
| In VPP v26.06, `ipsec_input_policy_match` matches inbound tunnel-mode PROTECT entries by `(spi, da, sa)` in `ip4_inbound_tun_protect_policies` (each referencing one `sa_id`), `ipsec_spd_entry_add_del_v2` matches an SPD entry by its entire struct content rather than upserting by selector, and `ipsec_sad_entry_del` can return `retval == 0` while an SPD entry still references the SA. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_input.c ipsec_input_policy_match, internal/component/ike/dataplane/vpp.go removeInstalled, internal/component/ike/dataplane/vpp_policy.go InstallPolicy | verified: read `ipsec_input.c` at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and observed `deleteSAD` returning 0 with a referenced SA in `vpp.go` (`removeInstalled`) | 2026-12-26 |
| In VPP v26.06, `ipsec_set_interface_spd` stores one `spd_index` per `sw_if_index` in `im->spd_index_by_sw_if_index` (so one SPD may bind to multiple interfaces), refuses an add on an interface that already holds an SPD with `VNET_API_ERROR_SYSCALL_ERROR_2`, and enables `ipsec4/6-output-feature` on `ip4/6-output` (egress interface) and `ipsec4/6-input-feature` on `ip4/6-unicast` (receiving interface). | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.c ipsec_set_interface_spd, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_output.c ipsec_output_inline | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` | 2026-12-26 |
| In VPP v26.06, `ipsec_spd_interface_dump` (`vl_api_ipsec_spd_interface_dump_t_handler`) emits each bound interface's 0-based `im->spds` pool index (`spd_index`), not the user-assigned `spd_id` (`ipsec_spd_dump` resolves `spd_id` through `im->spd_index_by_spd_id`). | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c vl_api_ipsec_spd_interface_dump_t_handler send_ipsec_spd_interface_details vl_api_ipsec_spd_dump_t_handler, internal/component/ike/dataplane/vpp_real_integration_test.go realVPPSPDIfaceBindings | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and observed live on VPP v26.06 where SPD ID 1 reported `spd_index = 0` in `ipsec_spd_interface_details` | 2026-12-27 |
| In VPP v26.06 policy-mode SPD (`ipsec4_input_node` / `ipsec6_input_node` with Ze patch `0109`), both bare ESP (`proto 50`, `esp0 = ip0 + l3_len`) and UDP-4500 ESP (`proto 17`, `dst_port == 4500`, non-zero SPI, `esp0 = udp0 + 8`) enter `ipsec_esp_packet_process`, match `IPSEC_SPD_POLICY_IP4_INBOUND_PROTECT` (or IPv6) by `(spi, da, sa)` without checking `IPSEC_SA_FLAG_UDP_ENCAP` or `is_udp`, and call `vlib_buffer_advance(b[0], (u8 *) esp0 - (u8 *) ip0)` before `esp4-decrypt`/`esp6-decrypt`; in `esp_decrypt_post_crypto`, tunnel mode (`!irt->is_transport`) never reads `irt->udp_sz` (whereas transport mode reads fixed `irt->udp_sz`); `ipsec_sa_add_and_lock` registers UDP port 4500 in `udp-local` (after `ip4-lookup`) when `IPSEC_SA_FLAG_UDP_ENCAP` is set on an inbound SA; and `format_ipsec_sa` prints `tx/rx:[packets:%Ld bytes:%Ld]`, `inbound seq %lu`, and `SA replayed packet:[packets:%Ld]` (`foreach_ipsec_sa_err`) for `show ipsec sa <index>`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_input.c ipsec4_input_node ipsec6_input_node ipsec_esp_packet_process, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/esp_decrypt.c esp_decrypt_post_crypto, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.c ipsec_sa_add_and_lock, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec.c ipsec_register_udp_port, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_format.c format_ipsec_sa, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.h foreach_ipsec_sa_err, third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch, internal/le/test/deployment/vppevidencecleartext.go runCleartextProbe parseVPPSACounters | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and patch `0109`, and measured live on patched `ze-vpp-deployment` (`e1b8e94eef`, `./le test deployment vpp scenario ipsec`, `TestVPPRealCleartextProbe`): VPP v26.06 renders `foreach_ipsec_sa_err` descriptions with literal double quotes via `#desc` (e.g. `"SA replayed packet":[packets:0]`); SA #1 (`UDPEncap: false`, SPI `0x45450001`) decrypted bare ESP seq=1, UDP-4500 non-zero-checksum seq=2, and UDP-4500 zero-checksum seq=3 (`packets` 0->1->2->3, `inbound seq` 0->1->2->3) and dropped cross-form UDP-4500 seq=1 replay (`replayed` 0->1); SA #2 (`UDPEncap: true`, SPI `0x45450002`) decrypted UDP-4500 seq=1 and bare ESP seq=2 (`packets` 0->1->2, `inbound seq` 0->1->2) while `probe-ike-udp4500-keepalive` and `probe-ike-udp4500-nonesp` bypassed `ipsec4-input-feature` intact | 2026-12-27 |
| In VPP v26.06, `ipsec_sa_v5_dump` (`send_ipsec_sa_v5_details`) walks every SA and emits `entry` (`ipsec_sad_entry_v4`, including `anti_replay_window_size` from `irt->anti_replay_window_size`, whereas `replay_window` on v3/v4/v5 is the 64-bit sliding bitmap `ipsec_sa_anti_replay_get_64b_window(irt)`), encodes `entry.tunnel` only when `IS_TUNNEL` is set, and emits `stat_index` indexing the combined counter vector `/net/ipsec/sa` (`vlib_combined_counter_main_t ipsec_sa_counters`, zeroed per SA on creation); `ipsec_spds_dump` walks every SPD's `spd_id`, and `ipsec_spd_dump` emits every entry of a given `spd_id` across all `ipsec_spd_policy_type_t` buckets when `sa_id == ~0` (`0xffffffff`). | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c vl_api_ipsec_sa_v5_dump_t_handler send_ipsec_sa_v5_details vl_api_ipsec_spds_dump_t_handler vl_api_ipsec_spd_dump_t_handler send_ipsec_spd_details, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.h ipsec_sa_anti_replay_get_64b_window, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.c ipsec_sa_counters, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec.api ipsec_sa_v5_details, internal/component/ike/dataplane/vpp_real_readback_integration_test.go TestVPPRealReadbackProbe, c510cdaa10 | verified: read from source at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, checked generated GoVPP types in `vendor/go.fd.io/govpp/binapi/ipsec/ipsec.ba.go`, and verified live on patched VPP v26.06 (`./le test deployment vpp scenario ipsec`, `probe-readback`: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144` at commit `c510cdaa10`) | 2026-12-27 |
| In VPP v26.06, `ipsec_add_del_policy` enforces `ipsec_sa_find_and_lock(policy->sa_id)` on a `PROTECT` add (returning `VNET_API_ERROR_SYSCALL_ERROR_1`, -11, when the referenced SA is absent) and returns `VNET_API_ERROR_UNIMPLEMENTED` (-9) on an `IPSEC_API_SPD_ACTION_RESOLVE` add. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd_policy.c ipsec_add_del_policy, internal/component/ike/dataplane/vpp_real_readback_integration_test.go TestVPPRealReadbackProbe, c510cdaa10 | verified: observed live on patched VPP v26.06 during `./le test deployment vpp scenario ipsec` runs (`vpp-readback-1..3`) and checked against `src/vnet/ipsec/ipsec_spd_policy.c` | 2026-12-27 |
| In VPP v26.06 policy-mode SPD (`esp_encrypt.c`, `ipsec_output.c`), `esp4-encrypt` and `esp6-encrypt` encapsulate outbound tunnel packets and forward via `ort->dpo` onto the WAN interface. Those packets re-enter `ipsec4-output-feature` or `ipsec6-output-feature` with no skip flag. Without an outbound `(local/32 -> remote/32, proto=ESP/AH)` BYPASS entry, VPP drops every encrypted tunnel packet with `IPSec policy (no match)`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/esp_encrypt.c, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_output.c ipsec_output_inline, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b test/test_ipsec_esp.py, internal/component/ike/dataplane/vpp_policy.go ensureTunnelEncapBypass, e841bde7c9 | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and measured live on `ze-vpp-deployment` (`./le test deployment vpp scenario ipsec-vpp-tunnel`). Five outer ESP packets dropped with `IPSec policy (no match)` before `e841bde7c9`. All five bypassed out `tap52` with outbound-only `tunnel-encap-bypass`. | 2026-12-27 |
| In upstream VPP v26.06, `tunnel_encap_fixup_4o4_w_chksum` (`src/vnet/tunnel/tunnel_dp.h`) passes `outer->tos` instead of `outer->flags_and_fragment_offset` to `ip_csum_update` when copying DF. That leaves the outer IPv4 header checksum invalid on inner DF=1 packets under `df-bit copy`. Linux `ip_rcv_core` drops every encrypted packet under `/proc/net/snmp` `Ip: InHdrErrors`. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/tunnel/tunnel_dp.h tunnel_encap_fixup_4o4_w_chksum, third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch, internal/le/test/deployment/vppevidenceipsec_tunnel.go runIPsecVPPTunnel, 82e662d8e2 | verified: measured live on `ze-vpp-deployment` (`./le test deployment vpp scenario ipsec-vpp-tunnel`). Before patch `0110`, ping got 0/5 replies and peer `Ip: InHdrErrors` reached 5. After patch `0110` at `82e662d8e2`, 5/5 encrypted ICMP echoes passed (VPP out 5pkts/520B, in 5pkts/600B, Linux XFRM 5pkts/420B each way, 0 failures). | 2026-12-27 |
| On Linux v7.3, `verify_replay` (`net/xfrm/xfrm_user.c`) requires `XFRMA_REPLAY_ESN_VAL` with `p->replay_window == 0` whenever `XFRM_STATE_ESN` is set. For `XFRM_SA_DIR_OUT`, `verify_replay` requires `rs->replay_window == 0`, `rs->bmp_len == 0`, `rs->seq == 0`, and `rs->seq_hi == 0`. `xfrm_init_replay` (`net/xfrm/xfrm_replay.c`) refuses `replay_window == 0` only when `!x->dir \|\| x->dir == XFRM_SA_DIR_IN` and accepts `XFRM_SA_DIR_OUT` with `XFRM_REPLAY_MODE_ESN`. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_user.c verify_replay, https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_replay.c xfrm_init_replay, vendor/github.com/vishvananda/netlink/xfrm_state_linux.go writeReplayEsn xfrmStateAddOrUpdate xfrmStateApplyESN, internal/le/vendorpatch/patches/netlink-xfrm-11-state-esn-outbound-zero-window.patch, internal/component/ike/dataplane/xfrm_esn_integration_linux_test.go TestXFRMESNInstallAndReadback, f56d05c11b, e653d1443c | verified: measured live on Linux `7.3.0-ze` netns (`TestXFRMESNInstallAndReadback` PASS, `./le test unit pkg vendor-patches` PASS) and across all 5 strongSwan 6.1.0 ESN interop scenarios (`esn-extended-only-refused`, `esn-both-offered`, `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan` all PASS with bidirectional ESP traffic at `e653d1443c`). | 2026-12-27 |
| In VPP v26.06, `ipsec_sa_flags_decode` and `ipsec_sad_flags_encode` (`src/vnet/ipsec/ipsec_types_api.c`) map `IPSEC_API_SAD_FLAG_USE_ESN` (`0x01`) directly to `IPSEC_SA_FLAG_USE_ESN`. `ipsec_sa_add_and_lock` (`src/vnet/ipsec/ipsec_sa.c`) selects `m->esn_alg` when `USE_ESN` is set and does not require `USE_ANTI_REPLAY`. `ipsec_sa_init_runtime` sets `irt->use_esn` on inbound and `ort->cached.use_esn` and `ort->cached.integ_add_seq_hi` on outbound. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.c ipsec_sa_add_and_lock ipsec_sa_init_runtime, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_types_api.c ipsec_sa_flags_decode ipsec_sad_flags_encode, vendor/go.fd.io/govpp/binapi/ipsec_types/ipsec_types.ba.go, internal/component/ike/dataplane/vpp_real_integration_test.go realVPPESNInstallAndReadback, f56d05c11b, e653d1443c | verified: measured live on patched VPP v26.06 (`./le test deployment vpp scenario ipsec` PASS at `e653d1443c`, including `realVPPESNInstallAndReadback` installing inbound+outbound `USE_ESN` SAs with `ReplayWin: 64` / `0` and reading back `SAInfo.ESN == true` via `ipsec_sa_v5_dump`). | 2026-12-27 |
| VPP v26.06 ends no IPsec SA by time. An SA goes when its last reference goes: the one of its creator, and one for each SPD entry or tunnel protection that names it. An outbound SA at its last sequence number drops its packets and stays. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.h ipsec_sa_t, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.c ipsec_sa_del ipsec_sa_unlock_id ipsec_sa_last_lock_gone, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_types.api ipsec_sad_entry_v4, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/esp.h esp_seq_advance | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. `ipsec_sa_t` and the add message hold no lifetime. A search of `src/vnet/ipsec` for `lifetime`, `expir`, `timer`, `vlib_time_now` and `VLIB_NODE_TYPE_PROCESS` finds nothing, while `VLIB_INIT_FUNCTION` in the same search is found. The `ikev2` plugin of VPP has a process node of its own for the SAs that it negotiated. Not run | 2027-01-01 |
| VPP v26.06 gives an IPsec SPD and an IPsec SA no name, tag or owner. Each has the number that its creator chose, and no message that adds or dumps one carries a text. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.h ipsec_spd_t, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.h ipsec_sa_t, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec.api ipsec_spd_add_del ipsec_spds_details ipsec_sa_v5_details, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_types.api ipsec_sad_entry_v4 | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, these structures and messages whole. The one `name` field of `ipsec.api` is that of a crypto backend (`ipsec_backend_details`). Not run | 2027-01-01 |
| In VPP v26.06, `ipsec_add_del_policy` puts a new SPD entry ahead of the entries of its type with the same priority, so of two outbound entries of one priority the one added last is tried first. Inbound, with Ze patches `0106` and `0109`, DISCARD wins at equal priority. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd_policy.c ipsec_add_del_policy, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec.c fp_spd_ipv4_out_is_enabled, third_party/vpp-patches-v26.06/0106-ipsec-judge-unprotected-inbound-traffic.patch, third_party/vpp-patches-v26.06/README.md | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, for the lookup without the fast path, which VPP leaves off by default. The inbound rule is the one the two Ze patches state. Not run | 2027-01-01 |
| In VPP v26.06 the IPv4 outbound lookup (`ipsec_output_policy_match_n`) reads the SPD entries in groups of four, in priority order. In each group it tries only the first entry whose addresses match. When the protocol or the ports of that entry do not match, it goes to the next group, and the other entries of the group are not tried. The IPv6 outbound lookup tries every entry. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_output.h ipsec_output_policy_match_n ipsec6_output_policy_match, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd_policy.h ipsec_spd_ip4_range_match_slot, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vppinfra/vec_bootstrap.h vec_foreach_index | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`, for the lookup without the fast path. The grouped lookup came with VPP commit `9d92e18dfc` (2026-03-31), and no Ze patch changes the file. Run on the patched VPP v26.06 on 2027-01-01 (check `vpp-tries-each-ipsec-entry`): VPP encrypted each packet by the tunnel entry although an earlier entry of the same group of four had the same addresses and another protocol, so the entry was not passed over | 2027-01-01 |
| VPP v26.06 takes any 32-bit number as the id of an IPsec SPD. It refuses one that is in use with -116 (`ENTRY_ALREADY_EXISTS`), and the delete of an unknown one with -6 (`NO_SUCH_ENTRY`). 0 is an ordinary id. The API also takes 4294967295, but the CLI refuses that number. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.c ipsec_add_del_spd, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c vl_api_ipsec_spd_add_del_t_handler vl_api_ipsec_spds_dump_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_cli.c ipsec_spd_add_del_command_fn ipsec_spd_bindings_show_all, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec.c ipsec_init | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. The id is a `u32` key of the hash `spd_index_by_spd_id`, and no check limits it. `show ipsec spd bindings` prints it as a signed number, so an id from 2147483648 shows as negative. Ze patches `0106` and `0109` change no line that makes, deletes, lists or binds an SPD. Run on the patched VPP v26.06 on 2027-01-01 (`./le test deployment vpp scenario ipsec`): the answers were as read | 2027-01-01 |
| VPP v26.06 takes any 32-bit number as the id of an IPsec SA, apart from the SPD ids. It refuses one that is in use with -116, and the delete of an unknown one with -6. 0 is an ordinary id. In `ipsec_spd_dump`, the SA id 4294967295 asks for every entry. The `ikev2` plugin of VPP gives its own SAs the ids from 2147483648. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.c ipsec_sa_add_and_lock ipsec_sa_unlock_id, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c vl_api_ipsec_sad_entry_add_del_v3_t_handler vl_api_ipsec_sa_v3_dump_t_handler vl_api_ipsec_spd_dump_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/plugins/ikev2/ikev2.c ikev2_mk_local_sa_id ikev2_mk_remote_sa_id, third_party/vpp-patches-v26.06/bundle-plugins.txt | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. The id is a `u32` key of the hash `sa_index_by_sa_id`, and no check limits it. A search of `src` finds no other caller of `ipsec_sa_add_and_lock` than the API, the CLI and `ikev2`, which the bundle of Ze does not hold. Ze patches `0106` and `0109` change no line that makes, deletes or lists an SA. Run on the patched VPP v26.06 on 2027-01-01 (`./le test deployment vpp scenario ipsec`): the answers were as read | 2027-01-01 |
| In VPP v26.06 an IPsec SPD id is free again when its delete answers 0. An SA id is free again only when the last reference to the SA is gone. The delete of an SA drops one reference, answers 0, and does not check whose reference it was. So a second delete takes the reference of an SPD entry that still uses the SA. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.c ipsec_add_del_spd, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_sa.c ipsec_sa_unlock_id ipsec_sa_unlock ipsec_sa_last_lock_gone ipsec_sa_del, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd_policy.c ipsec_add_del_policy | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Each delete takes the id out of its hash before it answers, for an SA in `ipsec_sa_del`. Run on the patched VPP v26.06 on 2027-01-01 (`./le test deployment vpp scenario ipsec`): the answers were as read | 2027-01-01 |
| In VPP v26.06 the delete of an IPsec SPD first takes it off each interface. It frees the lists of entries and not the entries, so an SA that a PROTECT entry named keeps the reference of that entry and stays. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.c ipsec_add_del_spd, internal/component/ike/dataplane/vpp.go vppBackend.spdEntries | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. It agrees with the measurement recorded at `vppBackend.spdEntries`, where the SA of a PROTECT entry stayed after such a delete | 2027-01-01 |
| VPP v26.06 keeps the IPsec SPD of an interface number when the interface is deleted, and turns the IPsec features of that number off. A new interface can get the same number. `ipsec_spd_interface_dump` then lists it as bound, VPP judges none of its packets, and it refuses to bind an SPD there with -12 until the old binding is taken away. VPP refuses an unbind for a number that no interface has with -2. `feature_is_enabled` answers whether the features are on. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.c ipsec_set_interface_spd, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_api.c vl_api_ipsec_interface_add_del_spd_t_handler vl_api_ipsec_spd_interface_dump_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/feature/feature.c vnet_feature_add_del_sw_interface, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/feature/feature_api.c vl_api_feature_is_enabled_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/interface.c vnet_create_sw_interface_no_callbacks | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Only `ipsec_set_interface_spd` writes `spd_index_by_sw_if_index`, and the one interface callback under `src/vnet/ipsec` serves tunnel protection (`ipsec_tun_interface_add_del`). Interface numbers come from a pool that gives a freed one out again. Run on the patched VPP v26.06 on 2027-01-01 (`./le test deployment vpp scenario ipsec`, check `ipsec-dead-binding`): each answer was as read | 2027-01-01 |
| In VPP v26.06 a yes of `feature_is_enabled` for an outbound IPsec feature proves nothing. `vnet_feature_is_enabled` answers a negative error when the interface number is past the end of the list of the arc, and the API handler makes it a yes with retval 0. An unknown arc or feature name gets a yes in the same way. The lists of the unicast arcs reach each interface from its creation, so the two inbound features have a true answer. VPP judges the unicast packets of an interface with an SPD when `ipsec_spd_interface_dump` lists that SPD there and the four features answer yes. An unbind that names another SPD than the bound one answers 0, and takes the outbound features alone away. | https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/feature/feature.c vnet_feature_is_enabled, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/feature/feature_api.c vl_api_feature_is_enabled_t_handler, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ip/ip4_forward.c ip4_sw_interface_add_del, https://github.com/FDio/vpp c3200b88dc46bd380f00a49ca3392a102cc1980b src/vnet/ipsec/ipsec_spd.c ipsec_set_interface_spd | verified: read at pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b`. Run on 2027-01-01: an interface that never had an SPD answers yes for both outbound features and no for both inbound ones. The unbind with another SPD was not run | 2027-01-01 |
| Linux v7.3 gives a new XFRM policy the index that its writer asks for, and another one when that index is in use. A policy that replaces another one keeps the index of the first. The kernel refuses an index whose low bits name another direction. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_gen_index xfrm_policy_insert, https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_user.c verify_newpolicy_info | verified: read these functions in the Linux v7.3 source. Not run | 2027-01-01 |
| Of two XFRM policies with one priority that match a packet, Linux v7.3 takes the older one. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_policy_insert_list __xfrm_policy_eval_candidates | verified: read these functions in the Linux v7.3 source. A new policy goes behind those of its priority. Not run | 2027-01-01 |
| Linux v7.3 puts a new XFRM policy in before it takes the one that it replaces out, under one lock. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_policy_insert | verified: read this function in the Linux v7.3 source. Not run | 2027-01-01 |
| On Linux v7.3 an outbound XFRM policy with a template and without an SA drops the packet, and counts XfrmOutNoStates. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_lookup_with_ifid | verified: read this function in the Linux v7.3 source. Not run | 2027-01-01 |
| On Linux v7.3 an XFRM interface drops a packet whose lookup at its if_id gives no SA. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_interface_core.c xfrmi_xmit2 | verified: read this function in the Linux v7.3 source. Not run | 2027-01-01 |
| XFRM policies of Linux v7.3 belong to the network namespace and not to the process that wrote them, so they stay when it ends. A policy that is set on a socket goes with the socket. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_policy_insert, https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_user.c xfrm_add_policy | verified: read these functions in the Linux v7.3 source. No policy records its writer. Not run | 2027-01-01 |
| On Linux v7.3 a UNIX socket with an abstract name belongs to its network namespace. One socket of a type can have the name there, and the name is free when that socket closes. The bind asks for no privilege, and a program that connects to a listening one can read the user and the process that listen. | https://github.com/torvalds/linux v7.3 net/unix/af_unix.c unix_bind_abstract __unix_find_socket_byname unix_release_sock unix_listen | verified: read these functions in the Linux v7.3 source. Not run | 2027-01-01 |
| The command ip xfrm policy deleteall of iproute2 deletes every policy that its filters select, and takes the filters action, priority and index. The command ip xfrm policy setdefault takes one action for each direction that it names. | https://github.com/iproute2/iproute2 main ip/xfrm_policy.c xfrm_policy_list_or_deleteall xfrm_spd_setdefault | verified: read these functions in the iproute2 source. Not run | 2027-01-01 |
| strongSwan 6.1.0 installs a trap policy for a configured Child SA that has no SA, at a rank behind that of a tunnel. Its trap manager takes the trap policies out when it is flushed. | https://github.com/strongswan/strongswan 6.1.0 src/libcharon/sa/child_sa.c install_policies, https://github.com/strongswan/strongswan 6.1.0 src/libcharon/sa/trap_manager.c flush, https://github.com/strongswan/strongswan 6.1.0 src/libcharon/plugins/kernel_netlink/kernel_netlink_ipsec.c get_priority | verified: read these functions in the strongSwan 6.1.0 source. Not run | 2027-01-01 |
| When strongSwan 6.1.0 moves the policies of a tunnel to another address, it puts a drop policy in first. | https://github.com/strongswan/strongswan 6.1.0 src/libcharon/sa/child_sa.c update | verified: read this function in the strongSwan 6.1.0 source. Its comment gives the reason as avoiding traffic leaks. Not run | 2027-01-01 |
| strongSwan 6.1.0 has a mode drop for a configured Child SA, which installs a block policy behind the tunnels and the traps. | https://github.com/strongswan/strongswan 6.1.0 src/libcharon/sa/shunt_manager.c install_shunt_policy | verified: read this function in the strongSwan 6.1.0 source. Not run | 2027-01-01 |
| On Linux v7.4 an XFRM policy in FWD whose one template is optional, in tunnel mode, for ESP, with no reqid, no SPI and no source address accepts a packet that came in the clear, and a packet that came out of one tunnel-mode ESP SA, whichever SA that is. The kernel does not compare the destination of such a template. Ze's patches leave this comparison as it is. | https://github.com/torvalds/linux v7.4 net/xfrm/xfrm_policy.c __xfrm_policy_check xfrm_policy_ok xfrm_state_ok secpath_has_nontransport, https://github.com/torvalds/linux v7.4 include/net/xfrm.h xfrm_state_addr_cmp, deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch | verified: read these functions in the Linux v7.4 source, and the hunks of the patch in `__xfrm_policy_check`. Run on 2027-01-02 on Linux 7.4 with Ze's patches, in `TestForwardEntryWithAnOptionalTemplatePassesWhatAnotherTunnelBrought` (IPv4) and `TestForwardEntryWithAnOptionalTemplatePassesIPv6InsideAnIPv4Tunnel`: with the template, a packet out of another tunnel and one in the clear both passed. Without a template the first was refused (XfrmInTmplMismatch). The policy was listed with its optional template, and a delete by selector took it out | 2027-01-02 |
| Linux v7.4 refuses an optional tunnel-mode template in OUT, and takes it in IN and FWD. | https://github.com/torvalds/linux v7.4 net/xfrm/xfrm_user.c validate_tmpl | verified: read this function in the Linux v7.4 source. FWD took one on 2027-01-02 on Linux 7.4 with Ze's patches, in the two tests of the row above. IN and OUT were not run | 2027-01-02 |
| In the FWD check of Linux v7.4, the interface index of a policy selector is compared with the interface that the packet will leave on. Nothing compares the one that it came in on. So the index cannot tell a packet out of an SA from one of the LAN that leaves on the same interface. | https://github.com/torvalds/linux v7.4 net/xfrm/xfrm_policy.c __xfrm_decode_session __xfrm4_selector_match __xfrm6_selector_match xfrm_policy_match, https://github.com/torvalds/linux v7.4 include/net/xfrm.h xfrm4_policy_check xfrm6_policy_check | verified: read these functions in the Linux v7.4 source. Only the reverse check reads the incoming interface, and the FWD check is not one. Not run | 2027-01-01 |
| strongSwan 6.1.0 installs a forward entry for the outbound selectors of a tunnel only with `policies_fwd_out = yes`, and the default is no. The entry has no template, and one rank step behind a tunnel entry with equally long prefixes. Longer prefixes come first, so the forward entry of one tunnel can come before the inbound entry of another. Linux then refuses what the other one brought. | https://github.com/strongswan/strongswan 6.1.0 src/libcharon/sa/child_sa.c install_policies_outbound, https://github.com/strongswan/strongswan 6.1.0 src/libcharon/plugins/kernel_netlink/kernel_netlink_ipsec.c get_priority add_policy_internal, https://github.com/strongswan/strongswan 6.1.0 src/swanctl/swanctl.opt policies_fwd_out | verified: read these functions and the option in the strongSwan 6.1.0 source. The last sentence follows from `__xfrm_policy_check` of Linux v7.4. Not run | 2027-01-01 |
| On Linux 7.4 an inbound ESP SA with an if_id can set a mark (`XFRMA_SET_MARK`) on each packet that it decrypts. The packet keeps it through the XFRM interface, at prerouting, at forward and at postrouting, and its OUT lookup at if_id 0 compares it with the mark of a policy (`XFRMA_MARK`). So a policy with that mark passes what the tunnel brought, and passes no packet without the mark. | internal/component/ike/engine/tunnel_mark_delivery_integration_linux_test.go TestMarkedTunnelPacketsReachTheLAN | verified: run on 2027-01-02 on Linux 7.4 with Ze's patches, in IPv4 and IPv6. With the mark on the SA and on the policy the packet reached the LAN. Without either one it was dropped (XfrmOutPolBlock), and so was a packet of the host itself with the same destination. A packet from the WAN in the clear was dropped before that, in FWD (XfrmInNoPols) | 2027-01-02 |
| In the OUT lookup of a forwarded packet, Linux 7.4 compares the interface index of a policy with the interface on which the packet leaves, in IPv4 and in IPv6. A policy to the network of a LAN that names no interface also passes a packet for that network that a routing rule sends out of the WAN. With the index of the LAN interface it does not. | internal/component/ike/engine/tunnel_mark_delivery_integration_linux_test.go TestMarkedTunnelPacketsReachTheLAN | verified: run on 2027-01-02 on Linux 7.4 with Ze's patches, steps 4 and 5 of the test. With the index the packet was dropped (XfrmOutPolBlock). Without it the packet was seen in the clear on the WAN | 2027-01-02 |
| On Linux 7.4 `XFRM_MSG_MIGRATE_STATE` keeps the mark that an ESP SA sets, although the request names no mark. An SA that takes the place of another one in a rekey sets no mark unless its own install names one. | internal/component/ike/engine/tunnel_mark_delivery_integration_linux_test.go TestMarkedTunnelPacketsReachTheLAN, internal/component/ike/dataplane/xfrm_migrate_linux.go xfrmStateMigrationRequest | verified: run on 2027-01-02 on Linux 7.4 with Ze's patches, steps 7 to 9 of the test, in IPv4 and IPv6. The kernel listed the mark after the move, and the packet reached the LAN | 2027-01-02 |
| When the IN, FWD and OUT policies of one tunnel-mode ESP tunnel at if_id 0 have the same prefix on both sides, Linux 7.4 applies each of them to packets of both ways. With both addresses in that prefix, a packet in the clear is dropped in FWD and in IN (XfrmInTmplMismatch), also one from the LAN to the host. What the tunnel brings for the LAN goes back into the tunnel, and so does what the host sends to its own LAN, its IPv6 neighbor solicitations included. What the tunnel brings for the host arrives. | internal/component/ike/engine/tunnel_every_address_integration_linux_test.go TestTunnelForEveryAddressCutsTheLANOff | verified: run on 2027-01-02 on Linux 7.4 with Ze's patches and the policies that Ze installs, for 0.0.0.0/0, 10.0.0.0/8 and ::/0 twice, with a final entry that discards and with one that passes | 2027-01-02 |

## Redistribution source identity

The IPsec producer publishes each Child SA's remote prefix set with its own
nonzero uint32 source instance. It assigns the instance once on first source
publication and keeps it for add and remove. A rekey transfers the original
logical source to its successor, then publishes the added and removed
selectors. A selector retained by the rekey produces no event.

An independent
Child SA receives another instance even when its remote prefix, interface,
peer label or SPI equals another child's. This is source data on the route
bus, not admission to BGP or evidence of a FIB install.

The producer owns one checked process-local counter, with no retained source
history or allocation for each event. Exhaustion refuses a new identity
instead of wrapping. Rekey also refuses a successor already assigned to
another source. The forwarding guard still applies its real selector change
when source publication is refused.

Both refusals leave a coded warning and
a sticky runtime `ipsec-redistribution-source` doctor finding with the first
failure. IPsec has no producer replay to reconstruct the lost output, so a
later successful publication does not clear the finding. Its recovery is:

```sh
sudo systemctl restart ze
```
<!-- source: internal/component/ike/engine/child.go -- redistributeInstance -->
<!-- source: internal/component/ike/engine/redistribute.go -- childRouteSourceAllocator, emitRouteAdd, emitRouteRemove, rekeyTunnelRoutes, answerRedistributionSource -->
<!-- source: internal/component/ike/engine/doctor_runtime.go -- engineDoctorChecks -->
<!-- source: internal/component/ike/engine/register_doctor_codes.go -- codeDoctorIPsecRedistributionSource -->

## Decisions

**A `Dataplane` interface with Register, Load and Get, following the interface
backend pattern.** Embedding XFRM calls in the engine was rejected: the same
engine must support Linux XFRM and VPP.

**The dataplane package lives inside the IKE component, not under
`internal/plugins/`.** It is coupled to the SA lifecycle, not a standalone
plugin.

**Production backends register by plane name (`"kernel"` and `"vpp"`), separate
from test-only backends, with static capabilities for offline and cross-backend
verification.** Linux XFRM registers via `RegisterProduction("kernel",
newXFRMBackend)` in `register.go` with no `"xfrm"` alias or fallback. VPP
registers via `RegisterProduction("vpp", newVPPBackend)` in `register_vpp.go`
(`//go:build ze_vpp`). Only names registered through `RegisterProduction` appear
in `RegisteredBackends()` (`["kernel"]` in `!ze_vpp`, `["kernel", "vpp"]` in
`ze_vpp`).

That list feeds `ike`'s `DataPlaneSelector` and generated docs.
Test-only backends (`"noop"`, `zetest` `"recording*"`, and unit-test fakes)
register through `Register`. Operator configs refuse those test-only names,
while `ze.test.ike.dataplane` can still load them.

Backends declare static validation metadata through `RegisterCapabilities` and
`BackendCapabilities` (`PolicyInterfaceRequired`, `CatchAllUnavailable`,
`SACountersUnavailable`, and `SAOptionsCheck`). `verifyStaticBackendCapabilities`
queries `BackendCapabilitiesFor` during offline `ze config validate` and
cross-backend reload verification. That check runs directly against the
metadata, so the engine never instantiates the target backend or switches on
backend names. VPP registers `PolicyInterfaceRequired: true`,
`CatchAllUnavailable: false` (it enforces both `unmatched discard` and
`unmatched bypass` on its bound WAN SPD), `SACountersUnavailable: true`, and
`SAOptionsCheck: vppValidateSAOptions` (shared with
`vppBackend.SAOptionsSupported`). Linux kernel XFRM registers no static
capabilities, so offline validation keeps its existing DSCP parse contract while
online commits check live kernel capabilities.

The engine selects the active backend by `Load(ikeDataplaneNameFor(cfg))` at
Stage 2 configuration, not by auto-detection. On reload,
`applyReloadWithBackendSwitch` switches backends live. OSPFv3 RFC 4552 manual
IPsec remains Linux kernel XFRM and calls `GetOrLoad("kernel")`. That locked
step loads the kernel backend only when none is active, so OSPFv3 never replaces
a backend the IKE engine loaded.
<!-- source: internal/component/ike/dataplane/dataplane.go -- Register, RegisterProduction, RegisteredBackends, BackendCapabilities, RegisterCapabilities, BackendCapabilitiesFor, Load, GetOrLoad -->
<!-- source: internal/component/ike/dataplane/register.go -- init -->
<!-- source: internal/component/ike/dataplane/register_vpp.go -- init -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppValidateSAOptions, SAOptionsSupported -->
<!-- source: internal/component/ike/engine/config_verify_commit.go -- verifyStaticBackendCapabilities -->
<!-- source: internal/plugins/ospf/ipsec_install.go -- defaultDataplaneSource -->

**The outbound SPI of a Child SA is always the peer's number, never Ze's.**
It comes from SAr2, SAi2, or the SA payload of a CREATE_CHILD_SA. RFC 4303
Section 2.1 reserves SPI 0, so each of those four parsers refuses a peer SPI of
0, and `createFirstChildSA` refuses an SA that holds no peer SPI. A responder
refusing an SAi2 SPI of 0 refuses only the Child SA: its IKE_AUTH response
carries NO_PROPOSAL_CHOSEN in place of SAr2, and the IKE SA stays up childless
(RFC 7296 Section 2.21.2). RFC 7296 Section 3.10.1 lets either NO_PROPOSAL_CHOSEN
("SA payload values ... are not acceptable") or INVALID_SYNTAX ("some type,
length, or value was out of range") report it, and Section 2.21.2 makes
INVALID_SYNTAX delete the IKE SA, so IKE_AUTH answers the first. An earlier
version drew a random SPI in its place, which keyed an outbound SA the peer
never allocated.

<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse -->
<!-- source: internal/component/ike/engine/responder.go -- selectAuthChildSA -->
<!-- source: internal/component/ike/engine/responder.go -- buildChildlessAuthResponse -->
<!-- source: internal/component/ike/engine/rekey.go -- applyChildRekeyResponse, respondChildRekey -->

**One 1-second ticker drives dead peer detection and lifetimes, not a timer per
SA.** Detection intervals start at 10 seconds, so losing up to one second of
precision costs nothing and removes a goroutine per SA.

<!-- source: internal/component/ike/engine/dpd.go -- dead peer detection state and probe -->

**Volume lifetimes reuse that 1-second ticker and `ListSAs`, and refuse
counterless backends at commit.** When an `esp-group` sets `life-bytes` or
`life-packets`, `maintainSA` calls `sampleChildVolume` on its 1-second tick.
That helper calls `dp.ListSAs(child.IfID)` and matches outbound and inbound
states by `dataplane.IdentityOf`. It reads `SAInfo.BytesCurrent` and
`SAInfo.PacketsCurrent`, then feeds `max(out, in)` per counter monotonically
into `lifetimeState`.

Each unidirectional SA holds its own key and RFC 4301 SAD counters. Taking the
maximum avoids halving symmetric key limits and avoids `uint64` sum overflow.
Time-only tunnels (`!childLT.hasVolumeLimits()`) skip `ListSAs` completely.
Backends declare counter readback support through `dataplane.SACounterChecker`.
During `verifyIPsecCommit`, `verifyVolumeLifetimes` refuses non-zero
`life-bytes` or `life-packets` with an `opererr` when `SACountersSupported`
returns an error (such as VPP) or when the backend does not implement
`SACounterChecker`.

<!-- source: internal/component/ike/engine/established.go -- sampleChildVolume, maintainSA -->
<!-- source: internal/component/ike/engine/config_verify_commit.go -- verifyIPsecCommit, verifyVolumeLifetimes -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- SACounterChecker -->
<!-- source: internal/component/ike/dataplane/vpp.go -- SACountersSupported -->

**Transport-mode NAT substitution changes the selectors, not the outer addresses.**
`createFirstChildSA` normally takes `LocalAddr` and `RemoteAddr` from the operator's
`local-address` and `remote-address`. A negotiated MOBIKE tunnel instead uses its
authenticated current endpoints. The constructor takes `Selectors`, `TSLocal`
and `TSRemote` from the negotiated
set. On a transport-mode SA across a NAT that negotiated set carries the RFC 7296
Section 2.23.1 substituted addresses, so the policy Ze installs names the
addresses its own kernel will see on the wire. Nothing here reads the NAT verdict:
the substitution happened during negotiation and this constructor installs its
result.

Transport mode is why that is enough. There is exactly one IP header, the NAT
translates it, and ESP authenticates the ESP header and payload rather than the
IP header, so the translated header reaches the peer and matches the substituted
selectors. `XfrmStateEncap.OriginalAddress` stays unset.

The inner checksum is another matter. After it decapsulates ESP-in-UDP in
transport mode, Linux skips the check of the inner TCP or UDP checksum and leaves
the field as the peer wrote it, which is wrong once a NAT has changed an address.
RFC 3948 Section 3.1.2 allows that for TCP. For UDP it asks for a recomputed
checksum or a field set to zero, so that half of RFC3948-3.1.2-1 is a gap, under
the Linux limitation LL-XFRM-ESPINUDP-UDP-CHECKSUM (`linux-limitations.md`).
`natt-transport-inner-checksum` shows that both protocols are delivered with a
wrong checksum and does not read the field.
`TestEncapTransportLeavesInnerUDPChecksum` reads it.

<!-- source: internal/component/ike/engine/child.go -- createFirstChildSA -->

**A Child SA's UDP encapsulation ports come from its IKE SA, never from a constant.**
RFC 3948 Section 2.1 says "the Source Port and Destination Port MUST be the same as
that used by IKE traffic," and RFC 4555 Section 3.3 adds that the tunnel header
"(and port, if doing UDP encapsulation)" is "taken from the IKE_SA". Every Child SA
that needs encapsulation passes through one derivation, `childEncapPorts`, called by
`takeEncapPorts` from `newChildSA` (IKE_AUTH, CREATE_CHILD_SA in either direction)
and after `newRekeyedChild` (a rekey in either direction, which does not copy the
retired child's ports). The peer's port is the port of the IKE SA's authenticated
endpoint (`sa.peerEndpoint`), so a peer behind a NAT that rewrote its IKE source
port to Y gets ESP on Y, and a NAT-mapped peer port of 500 is followed like any
other. Ze's own port is the port of the NAT-T socket it sends IKE from (the MOBIKE
local path where MOBIKE recorded one), which the test-port hook binds off 4500, and
it is never 500 (RFC 7296 Section 2.23, "UDP encapsulation MUST NOT be done on port
500."). `installChildSA` writes those two ports and defaults nothing.

With no authenticated endpoint, or no NAT-T socket, there is no port to answer, so
the Child SA is refused with `errChildEncapPort` and nothing is installed. Where Ze
answers the exchange it refuses before sending (a childless IKE_AUTH response, or an
error notify). Where Ze initiated it, the peer has already installed its half, so Ze
sends a Delete listing its own inbound SPI of the pair, the SPI "as they would be
expected in the headers of inbound packets" (RFC 7296 Section 1.4.1), and keeps the
IKE SA; a refused rekey leaves the old Child SA in use and waits `rekeyRefusedWait`
before the next attempt. Both responders adopt the
authenticated endpoint before they build the first Child SA, so no production path
is expected to reach the refusal.

<!-- source: internal/component/ike/engine/create_child.go -- childEncapPorts -->

**Each declared state owns its complete directional selector set.** RFC 4301
Sections 4.4.2 and 5.2 require a received packet to match the selectors of the
SA that carried it. An SPD search alone can find a sibling SA's policy at the
same endpoints and request id. A backend declares complete scope representation
with `SAStateScopeInstaller`. Linux XFRM declares it, including its MOBIKE
wrapper. `installChildDataplane` constructs and validates both immutable scopes
from the expanded directional `childPolicies` before publishing either state.
The sets preserve each record's family, canonical prefixes, protocol, port masks
and interface index, with no covering selector. The 64-record limit applies
after expansion. Each state retains its independent XFRM interface id.
Transport requires one record and gives both states an independently owned
legacy selector identical to their own scope singleton. Noninitial-fragment
permission remains false because Ze does not negotiate `NON_FIRST_FRAGMENTS_ALSO`.
<!-- source: internal/component/ike/engine/child_scope.go -- childStateScope -->
<!-- source: internal/component/ike/engine/child.go -- installChildDataplane, childPolicies -->

Tests that isolate permitted fragment delivery and queue separation use an
explicit test-only SA fixture. It retains the complete directional selectors
and sets only their noninitial-fragment permission before the real backend
installs each state. Kernel readback must show that permission on both states
with unchanged selectors. These packet tests do not claim that IKE negotiated
`NON_FIRST_FRAGMENTS_ALSO`; production permission remains false.
<!-- source: internal/component/ike/engine/fragment_scope_fixture_linux_test.go -- fragmentPermittedDataplane.InstallSA, fragmentWantPermittedScope -->

The declaration states what the backend can represent. Every scoped XFRM SA
installation still requires the fresh full capability receipt described below;
a refusal never retries without scope. An undeclared backend, including VPP,
retains its existing selector and policy contracts and gains no per-SA scope
claim. The separate `InboundStateSelectorInstaller` contract still supplies
exactly representable legacy inbound selectors to backends that declare only
that contract. Kernel enforcement and packet proofs remain separate from this
engine wiring.
<!-- source: internal/component/ike/dataplane/state_scope.go -- SAStateScopeInstaller -->
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_linux.go -- SAStateScopeSupported, checkXFRMStateScopeCapabilities -->
<!-- source: internal/component/ike/engine/child.go -- installChildDataplane, tunnelStateSelectorSupported -->

**Carried kernel scope ABI.** The state-scope patch extends
ordinary XFRM netlink message construction with `XFRMA_STATE_SCOPE` (42). Its payload
is native-endian `u32 flags`, `u32 count`, then 1 through 64 existing
`xfrm_selector` records. Each record describes one directional inner flow;
the set is an OR, not a covering selector. Flag bit 0 records negotiated
noninitial-fragment permission. The parser rejects other flags, malformed
lengths, invalid families, noncanonical prefixes and masks, nonzero padding
or user selectors, and constrained fields for unsupported protocols. Specific
fields are accepted only for TCP, UDP, UDP-Lite, SCTP, ICMP and ICMPv6.
Transport mode retains one selector identical to its legacy selector.
<!-- source: deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch -- xfrm_state_scope_from_user -->

Each state gets an immutable, refcounted scope object, including an empty
identity for a legacy state. Rekeys get distinct objects. An unchanged-scope
mobility clone shares the object; a legacy host-to-host selector change gets
a distinct empty identity. Scoped selector changes and in-place scope updates
are refused. IN checks the receiving state's own set before the SPD; OUT
filters candidates through the directional set before choosing a valid state.
The ICMP state flag permits only the reverse-quote fallback. With it clear,
the error's own headers still have to match that state's set. The shared quote
decoder checks IPv4 IHL, IPv6 extensions and available bytes; an absent port
cannot match an exact zero port. Packet offload of a scoped state is refused;
crypto-only offload retains software checks.
<!-- source: deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch -- xfrm_state_scope_match, xfrm_state_clone_and_setup, xfrm_state_update, xfrm_icmp_flow_decode, xfrm_dev_state_add -->

The reverse-quote fallback runs only for an ICMP error. `icmp_rcv` re-checks a
message the inbound check refused only when its type is an error
(`icmp_is_err`: destination unreachable, source quench, redirect, time
exceeded, parameter problem), and `icmpv6_rcv` only below 128, so a non-error
message from outside the SA's selectors stays refused, counted once as the
state mismatch, whatever its bytes after the ICMP header say. The reverse check
then looks the message up as received (`xfrm_policy_lookup` on its own
headers): an inbound BLOCK policy it meets drops it (`XfrmInPolBlock`), unless
that policy carries `XFRM_POLICY_ICMP`. Ze sets that flag on the catch-all's
inbound discard alone, node-wide and per XFRM interface
(`catchAllYieldsToICMPErrorCheck`), so an operator `in` discard entry, any
protocol, drops the ICMP it names, while a consistent error still passes the
catch-all under `unmatched discard`. The readback reports the flag as
`ICMPErrorYield` on a discard, as `ICMPErrorReturn` on a protect policy and as
`ICMPErrorPayload` on a template-free forward allow (a transit gate, "Transit
traffic" below).
<!-- source: deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch -- icmp_rcv, icmpv6_rcv, __xfrm_policy_check -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- policyInfoFromKernel -->
<!-- source: internal/component/ike/dataplane/policy_role.go -- catchAllYieldsToICMPErrorCheck -->

`GETDEFAULT` appends read-only `XFRMA_ZE_CAPS` (43): four native-endian `u32`
values, `features`, `max_selectors`, `guard_refs` and `abi`. The ABI word must
equal `0x5a450001`; an absent or different receipt proves no support. Feature
bits are 0 for state scope, 1 for quote availability, 2 for fragment context,
3 for fragment gathering, 4 for strict ICMP final-policy mapping, 5 for the
error-only, discard-honouring ICMP reverse check, 6 for the mapping of a
forwarded ICMP error whose out lookup answers BLOCK ("ICMP error messages
carried by a Child SA" below) and 7 for the payload check of a forwarded ICMP
error that meets a transit gate ("Transit traffic" below). K1 advertises bits
0, 1, 5, 6 and 7; K2 adds bit 2
when both IP families are compiled.
K3 adds bit 3 only when `CONFIG_XFRM_FRAGMENT_GUARD` is built and its namespace
hooks initialized successfully.
Guard references belong to scoped states and
policies with a nonzero protocol or port mask, including socket policies and
template-free BYPASS/DISCARD. Construction gets ownership before publication;
state GC and final policy RCU destruction release it. The count has no disable
control and is independent of the FWD-default lease. A complete receipt
establishes the live kernel's advertised capabilities, not full packet proof.
The general scope boundary still requires the remaining validation below.
<!-- source: deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch -- xfrm_get_default, xfrm_state_scope_hold_guard, xfrm_policy_hold_fragment_guard, xfrm_state_gc_destroy, xfrm_policy_destroy_rcu -->
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- XFRM_ZE_CAP_FRAGMENT_GUARD, xfrm_fragment_guard_ready, xfrm_fragment_init -->

Ze's dataplane owns both attributes and their wire form. The vendored
netlink library knows neither: a state request carries the scope as an opaque
attribute in `XfrmState.ExtraAttrs`, which the library sends unchanged directly
after `xfrm_usersa_info`, and a state dump returns it there. The dataplane's
writer validates the flags, the count and every record before it writes into
the caller's buffer. Its reader applies the same record rules, copies each
record into the canonical `SAStateScope`, and preserves exact masks and both
address families. A second scope attribute on one state fails the dump. The
64-record limit counts canonical kernel selectors after policy expansion,
rather than negotiated traffic-selector pairs.
The dataplane reads the receipt from a fresh `GETDEFAULT` answer of the live
namespace, built by the same request function as the forward-default read.
The parser requires the exact ABI, selector limit and known feature bits.
A missing receipt, a duplicate receipt or an ignored request attribute proves
no support. Individual feature predicates retain partial K1 receipts without
claiming that the fragment path exists.
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_abi_linux.go -- xfrmStateScopeAttr, writeXFRMStateScope, xfrmStateScopeFromAttrs, parseXFRMStateScope, readXFRMZECapabilities, parseXFRMZECapabilities -->
<!-- source: internal/component/ike/dataplane/xfrm_forward_default_linux.go -- xfrmGetDefaultAnswer -->
<!-- source: vendor/github.com/vishvananda/netlink/xfrm_state_linux.go -- XfrmAttr, addXfrmExtraAttrs, xfrmStateAddOrUpdate, parseXfrmState -->

`SAParams.Scope` carries an immutable directional set constructed by
`NewSAStateScope` from the expanded policy records. The constructor rejects more
than 64 records and validates each prefix, port mask, protocol and interface
index. It owns `netip` prefix values, and `Selectors` returns independent copies.
A nil scope retains the direct caller's legacy `Sel` contract. XFRM preserves
the complete ordered set without a covering selector. Transport mode requires
one record and projects the same record into the legacy selector. A supplied
legacy selector must equal that singleton. VPP refuses an explicit scope before
sending an API request because its SAD entry cannot carry the set.
<!-- source: internal/component/ike/dataplane/state_scope.go -- SAStateScope, NewSAStateScope, Selectors -->
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_linux.go -- xfrmStateScopeFromParams -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppUnsupportedSA -->

Every explicit XFRM scope requires a fresh capability receipt with the exact
ABI and 64-record limit, and every feature bit from 0 through 3 and from 5
through 7.
Bit 4 is known and not required. This applies
even when that SA does not permit noninitial fragments. Partial K1 and K2
receipts remain readable evidence but cannot authorize an installation.
The check precedes state publication and ESP receiver setup. A missing,
unreadable or incomplete receipt returns `ErrSAOptionRefused`, retains any
read error and names the native Ze host-driver and runtime-kernel build
commands. It never becomes the platform-wide `ErrNotSupported` result.
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_linux.go -- checkXFRMStateScopeCapabilities, xfrmStateScopeRefusal -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- InstallSA -->

The engine's `ipsec-state-scope` runtime doctor check can report the same fresh
capability failure even before a Child SA attempt. It reads the applied configured
peer set, so waiting or not-yet-started sessions cannot hide the dependency.
With no configured peers or no backend checker it reports nothing; each request
rereads the live receipt. A failure preserves the installation gate's cause,
explanation and native runtime-kernel repair commands.
<!-- source: internal/component/ike/engine/doctor_state_scope.go -- answerStateScope, stateScopeCheckDecl -->
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_linux.go -- CheckSAStateScope -->

**Fragment context isolation.** K2 extends the existing
IPv4, local IPv6 and conntrack IPv6 fragment keys with the complete ordered
vector of scope identities and its length. Clear traffic has an empty vector;
legacy protected states still carry their distinct identities. Keys are fully
zeroed before their fields are filled. Existing full-key hashing and comparison
retain the addresses, fragment id, protocol, user, interface and zone separation
the family already supplies. Unchanged-scope migration keeps the same object
identity, while another SA or a rekey has its own identity.

Linux 7.4 adds a check of its own on top of the key: `inet_frag_queue_insert`
compares the security paths of a queue's fragments by state pointer
(`secpath_equal`) and drops the queue when they differ. A migration makes a new
state, so an inner datagram whose fragments arrive partly before and partly
after a MOBIKE move is dropped, although both parts share one queue. Ze keeps
that check: it loses one datagram and accepts nothing it should refuse. No test
sends such a datagram.

Queue construction holds each scope before publication, including an empty
queue left by a rejected first fragment. Final queue destruction releases every
hold, including failed hash insertion and namespace teardown. Each queue is
charged its larger allocation and the full bytes of every scope it retains,
even when a state or another queue shares that scope. The retained-object
charge remains until the final RCU destructor releases those references;
overflow is checked before publication. The existing fragment-directory memory
thresholds and timers govern these charges. One lightweight header supplies the
single transform-depth bound without importing XFRM's namespace-dependent
helpers into fragment-key declarations. The carried patch has compiled and
booted with K1 and K3 in Ze's native own-system guest. Bounded ANY-port
same-SA and mixed-SA packet checks have passed; the private K2 fault-kernel
run, remaining queue-lifetime checks and complete mixed-context proof remain
owed. These observations do not establish full queue-isolation support.
<!-- source: deploy/kernel/runtime/patches/0004-ip-fragment-xfrm-context.patch -- inet_frag_xfrm_context_init, inet_frag_xfrm_context_get, inet_frag_xfrm_context_put, inet_frag_alloc, inet_frag_destroy_rcu, ip4_frag_init, ip4_frag_free, ip6frag_init, ip6frag_free -->
<!-- test: internal/component/ike/engine/rfc4301_any_scope_fragment_context_integration_linux_test.go TestRFC4301AnyScopeFragmentsKeepSAIdentity -->

**Fragment gathering.** K3 is enrolled
as `deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch`. It rejects plaintext
fragments at the current authenticated transport-state boundary before
reassembly, and checks outbound fragments before transformation. IPv6 atomic
fragments and outer ciphertext fragmentation remain permitted. Native guest
checks have passed the complete `0xf` receipt, authenticated transport-fragment
rejection, whole/atomic/ciphertext and nested-tunnel controls, and bounded
IPv4 clear/forward and IPv6 raw-output port-policy cases. These checks do not
complete the full route's validation or its RFC discrimination records.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_input, xfrm6_fragment_allowed, xfrm_output_fragment_allowed -->
<!-- test: internal/component/ike/dataplane/rfc4301_complete_scope_integration_linux_test.go TestRFC4301KernelAdvertisesCompleteStateScope -->
<!-- test: internal/component/ike/engine/rfc4301_transport_fragment_boundary_integration_linux_test.go TestRFC4301TransportRejectsAuthenticatedIPv6PlaintextFragments -->
<!-- test: internal/component/ike/engine/rfc4301_transport_fragment_boundary_integration_linux_test.go TestRFC4301NestedTransportKeepsTunnelFragments -->
<!-- test: internal/component/ike/engine/rfc4301_ipv6_fragment_policy_integration_linux_test.go TestRFC4301IPv6RawOutputFragmentsRespectPortPolicies -->

The guard requires the optional
`CONFIG_XFRM_FRAGMENT_GUARD`, with built-in IPv6 and netfilter. It selects both
family defrag implementations as built-ins; XFRM with modular IPv6 can retain
scope support without compiling this guard. Dedicated XFRM defrag-user ranges
retain the existing conntrack helper's direction, bridge and visible zone
separation. The gather path does not create a connection or change NOTRACK,
marks or zones. IPv4 pre-routing queue expiration keeps the existing conntrack
rule that suppresses timeout errors for forwarded fragments.
Permanent namespace PRE_ROUTING and LOCAL_OUT hooks run immediately before conntrack defrag
and use the actual automatic guard count. The hooks reuse `ip_defrag` with
bottom halves disabled and `nf_ct_frag6_gather` with its existing queues.
IPv4 nonzero gather results and IPv6 `-EINPROGRESS` mean that the queue consumed
the skb; other IPv6 errors leave disposal to netfilter. Successful gathering
continues in the current hook invocation. IPv6 gather also returns zero for
some malformed fragments, so the hook checks that the fragment header was
removed before it reports a completed packet. Valid atomic fragments continue
without a queue. Jumbo fragments and incomplete or malformed fragments cannot
continue as a whole packet through this path.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_fragment_net_init, xfrm_fragment_net_exit, xfrm4_fragment_gather, xfrm6_fragment_gather -->
<!-- source: deploy/kernel/runtime/patches/0004-ip-fragment-xfrm-context.patch -- frag_expire_skip_icmp -->

After successful IPv6 PRE_ROUTING gathering, the receive hook reconstructs
the extension-header cursor from the retained offset-zero fragment's control
block and headers. It resumes after the IPv6 base header or an already
processed Hop-by-Hop header, leaving later extensions to the ordinary receive
parser. The completing fragment's header layout and absolute cursor cannot
replace that retained state: fragments may have different headers before the
Fragment header, and reassembly relocates the headers. LOCAL_OUT keeps its
existing route continuation. Native Linux validation on 16 November 2026 passed
the original 16-row IPv6 ANY matrix, including all four previously failing
same-SA Destination Options cases and all mixed-SA rejections, plus six
first-fragment Hop-by-Hop cases and the eight-test reached packet matrix.
The accepted kernel is `1b3b839f` (6a87), with matching image `913df5db17ebb20a`.
This validates the cursor repair; the wider three-point proof, RFC renewals and
separate fragment-contract and mapped-ICMP-return gaps remain open. The original
seven-test population also passed five times in one process, with no skips and
zero guest exits. The earlier batch-only receive loss remains unlocalized;
these passes establish no cause or fix for that observation.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm6_fragment_prerouting -->

Before a protected noninitial fragment enters a queue, every tunnel state in
its secpath must permit it. Historical transport entries do not describe the
now-visible inner tunnel fragment; the current authenticated transport boundary
checks exposed plaintext before it reaches gathering. Without the negotiated
flag, any nonzero port/type
mask in the state's selector set refuses the fragment and increments
`XfrmInStateMismatch`. A mixed ANY/constrained set still needs permission;
a protocol-specific set with only ANY ports does not. Whole-packet scope
matching stays in the K1 matcher after reassembly. Legacy states with port
masks also own a guard reference, even if their policies have ANY selectors.
State construction and migration initialize the selector before getting that
reference; final GC releases it.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_input, xfrm6_fragment_allowed, xfrm_state_noninitial_allowed, xfrm_state_scope_hold_guard, xfrm_fragment_inbound_allowed -->

The carried raw IPv4 and IPv6 paths defer their initial XFRM lookup while the
guard is active. Before ordinary routing they capture the original flow,
socket mark, bound-interface flag, IPv6 source preferences and an immutable
OUT socket-policy receipt, including explicit policy absence. The receipt
copies selectors, templates and policy values, owns a deep LSM security copy,
and contains no socket, namespace, device or original-policy pointer. Each
policy caches one current generation under its lock; migration refreshes that
generation while existing captures keep the old identity. The sender releases
its stack reference on every exit.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- raw_send_hdrinc, rawv6_send_hdrinc, xfrm_raw_route_capture, xfrm_policy_receipt_capture -->

Both IPv4 routing stages use `__ip_route_output_key`, which selects the ordinary
route without applying XFRM. The similarly named `ip_route_output_key` calls
`ip_route_output_flow` and performs an XFRM lookup with no socket. Using that
wrapper here classifies an incomplete flow before the captured authority can
apply. The normal `1b3b839f` kernel exposed this defect: the new IPv4 socket-policy
and marked-policy positive controls returned `EPERM` under namespace DISCARD.
The rebuilt normal kernel `d2eb6a14` with matching image `43a1d1b2ecccc59c`
passed the full state-scope capability check (mask `0xf`, ABI 1, 64 selectors).
The unchanged integration binary then passed both address families of
`TestRawSocketFragmentPolicyAuthority`, `TestRawSocketFragmentRouteAuthority`
and `TestRawSocketFragmentPolicyLifetime`, plus the original eight-test reached
packet matrix: eleven top-level tests passed with no skips, accepting the
two-call repair. A separate `TestFragmentSAReplacementKeepsQueuedIdentity` run
passed both IPv4 arrival orders but stopped before IPv6 SA removal: its
`Ip6ReasmReqds` assertion observes local IPv6 reassembly, while the carried guard
uses the separate netfilter queue. The preceding normal kernel also failed
`TestIPv6XFRMFragmentQueueCounter` because `XfrmFrag6Queued` was absent.
Normal kernel `f82654a4` with matching image `d9efda5bec4fd7f7` passed the
complete capability check and `TestIPv6XFRMFragmentQueueCounter` in both arrival
orders, without skips. The lifetime test now observes the guard's IPv6 queue
through `XfrmFrag6Queued`. On the same kernel and image,
`TestFragmentSAReplacementKeepsQueuedIdentity` passed both families and arrival
orders without skips. Same-SPI/key replacement kept old and new queues separate,
while whole and fresh-fragment controls delivered. The same three raw-socket
tests and original eight-test packet matrix also passed on this kernel and
image without skips. These regressions do not establish full queue isolation
or RFC conformance.
The earlier counter failures establish no packet-handling defect.
The earlier 35-run population remains evidence for the earlier kernel.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_fragment_route, xfrm_raw_route_capture -->
<!-- source: internal/component/ike/engine/fragment_sa_lifetime_integration_linux_test.go -- fragmentSALifetimeReassemblyRequests -->
<!-- test: internal/component/ike/engine/fragment_sa_lifetime_integration_linux_test.go TestFragmentSAReplacementKeepsQueuedIdentity -->
<!-- test: internal/component/ike/engine/fragment_sa_lifetime_integration_linux_test.go TestIPv6XFRMFragmentQueueCounter -->

With `CONFIG_XFRM_STATISTICS`, the carried patch exports `XfrmFrag6Queued` in
each network namespace's `xfrm_stat`. It counts successful IPv6 fragment
insertions that leave an XFRM guard queue incomplete. The retained queue's
defrag-user range selects input, output and bridge traffic, including visible
zones. The queue directory's network namespace owns the counter increment.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- LINUX_MIB_XFRMFRAG6QUEUED, xfrm_mib_list, nf_ct_frag6_queue, IP6_DEFRAG_XFRM_IN, __IP6_DEFRAG_XFRM_BRIDGE_IN_END -->

The counter excludes duplicates, completing fragments, failed insertions and
failed reassembly. Whole packets, atomic fragments and ordinary conntrack
queues do not increment it. It measures incomplete admissions, not current
queue occupancy or authentication. Locked-thread readers use
`/proc/thread-self/net/xfrm_stat` to observe their current network namespace.
The native regression observed one increment per unique pending admission in
both arrival orders. Authenticated duplicates, completion and whole controls
left the count unchanged, and the peer namespace stayed zero.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- nf_ct_frag6_queue, xfrm6_fragment_gather -->
<!-- source: internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go -- espPolStat -->
<!-- test: internal/component/ike/engine/fragment_sa_lifetime_integration_linux_test.go TestIPv6XFRMFragmentQueueCounter -->

A private skb extension owns another
reference and survives clone and first-fragment reassembly. Its presence also
requires the final lookup after the last guarded object is destroyed.
LOCAL_OUT decodes each deferred whole packet and every completed datagram,
then replaces its route through ordinary routing and XFRM lookup using the
capture. Every IPv6 source-selection, fallback and optimistic-DAD route lookup
uses the captured bound-interface and source-preference values. The completing
socket supplies neither route parameters nor policy authority.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_raw_route_save, xfrm_fragment_local_out, xfrm_fragment_route, ip6_dst_lookup_params -->

Socket-policy
lookup materializes an unpublished, dead policy with another deep security
copy and reuses the ordinary selector, mark, LSM, expansion and bundle paths.
It inserts no state-cache links and owns no guard, timers or offload device;
normal policy destruction releases it without accessing its namespace.
A decode or route failure drops the packet. Successful lookup removes the
extension from that skb. Ordinary whole UDP keeps its existing route producer.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_policy_from_receipt, xfrm_lookup_raw, xfrm_fragment_route, detached_receipt -->

Both fragment keys include canonical raw authority beside the complete SA
vector and existing IP, user, interface and zone identity. They copy each
flow-common member into a zeroed key, then add the deferred-presence flag,
family, IPv6 flowlabel, captured socket values and receipt identity. Equal
contexts with absent policies can combine across sockets; unequal authority
or policy generations cannot. Queue construction owns a receipt reference
even when the first fragment is later rejected.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- inet_frag_raw_authority, inet_frag_xfrm_context_get -->

Queues charge each receipt's
actual allocation and security-copy allocation, and each successfully inserted
skb's extension allocation plus its retained receipt bytes. Inactive allocated
extension slots are included. Overflow rejects before publication or insertion;
the charge stays until final RCU queue destruction. These charges bound
queue-retained references. A live policy separately owns its single current
cached receipt. Socket skb truesize and write-memory accounting stay with
their existing owners.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_policy_receipt_size, inet_frag_xfrm_context_get, inet_frag_queue_insert, inet_frag_xfrm_context_put -->

COW takes receipt refs for
all allocated slots, including inactive ones; exclusive deletion clears its
receipt, shared deletion retains it, and inactive-slot reuse releases it.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- SKB_EXT_XFRM_RAW_ROUTE, skb_ext_add, __skb_ext_del, __skb_ext_put -->

The transmit transform checks noninitial-fragment permission before it changes
the inner headers. Selector checks remain in the original state lookup, so
an ICMP error retains its authorized reverse-quote mapping. Before IPv6 inner
fragmentation, every state in the bundle must permit the resulting tails.
Otherwise the permitted branch transforms the whole packet and lets the outer
output path fragment it. Existing explicit local DONTFRAG and PMTU errors keep
their earlier priority.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm_output_fragment_allowed, xfrm_output_one, __xfrm6_output -->

The carried patch includes the raw-authority correction and current
authenticated transport-boundary check. Complete route and transmit-path
validation, queue-lifetime checks and renewed RFC discrimination records
remain owed. The constrained fragment-context fixture is unresolved; the
bounded passing cases do not replace that proof or establish full support.
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- XFRM_FRAGMENT_GUARD, nf_ct_defrag_user, nf_ct6_defrag_user -->

**A tunnel-mode state with no selector carries `XFRM_STATE_AF_UNSPEC`.** A zero
selector is not "any family" to the kernel. `copy_from_user_state`
(`net/xfrm/xfrm_user.c`) runs `if (!x->sel.family && !(p->flags &
XFRM_STATE_AF_UNSPEC)) x->sel.family = p->family;`, so without the flag the state
takes the outer family. `xfrm_state_look_at` then skips it for a flow of the other
family (`x->sel.family != family`), and an IPv6 packet routed into an IPv4-outer
Child SA is dropped as `XfrmOutNoStates` while the SA reports up. RFC 4301 Section
5.1.2 says "IPsec allows the IP version of the encapsulating header to be different
from that of the inner header." With the flag the selector family stays
`AF_UNSPEC`, `__xfrm_init_state` fills the tunnel inner mode of both families, and
`xfrm_ip2inner_mode` picks one for each decapsulated packet. `xfrmStateFromParams`
sets the flag (`netlink.XfrmState.AFUnspec`, a field Ze's vendored-module patch
`internal/le/vendorpatch/patches/netlink-xfrm-07-state-af-unspec.patch` adds) only for tunnel
mode with a nil `SAParams.Sel`. Transport mode, the OSPF RFC 4552 states and any
state given a selector keep that selector and its inner family. The outbound
tunnel state leaves `Sel` nil, so cross-family output still takes the flag path;
a single-pair inbound state knows its negotiated inner family explicitly.
What enters the state is still decided by the policies: one per negotiated
selector pair and direction, bound to the Child SA's `if_id`. The outer pair stays one family, and
`xfrmStateFromParams` refuses a mixed pair (RFC 4301 Section 4.4.2.1). Readback
decodes the endpoints with the message family, never the selector's, so a flagged
state is still reported with its outer family.

<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmStateFromParams -->

**A dual-family proposal narrowed to one family on a VTI installs that family alone.**
A peer whose `traffic-selector` list holds an IPv4 entry and an IPv6 entry proposes
both, in list order (`proposeChildTSPayloads`), and records them as the ceiling in
`SA.ProposedChildPairs`. RFC 7296 Section 2.9: "When the responder chooses a subset
of the traffic proposed by the initiator, it narrows the Traffic Selectors to some
subset of the initiator's proposal (provided the set does not become the null set)."
A responder that keeps one family is such a subset, so `recordInitiatorSelectorsIn`
accepts it when each answered pair sits inside one proposed entry, and records only
the answered pairs in `SA.NegotiatedPairs`. `createFirstChildSA` builds the Child SA's
selectors from `NegotiatedPairs`, never from the proposal, so `childInstalledPolicies`
emits the in, forward and out policies of the answered family, each with the `if_id`
`resolveIfID` read from the bound xfrm interface. Nothing of the dropped family
reaches the kernel: a policy for it on the `if_id` would pull that family's traffic
into an interface whose SA does not carry it. The state pair keeps the outer family
and the flag above, so IPv6 inside an IPv4 outer pair finds its state.
`TestDualFamilyProposalNarrowedToIPv6InstallsVTIPolicy` drives this from the parsed
configuration to a fake dataplane, and the `vti-ipv6-inner-ipv4-outer` interop
scenario runs it against strongSwan.

<!-- source: internal/component/ike/engine/rekey.go -- proposeChildTSPayloads -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- recordInitiatorSelectorsIn -->
<!-- source: internal/component/ike/engine/child.go -- createFirstChildSA, childInstalledPolicies -->

**Every negotiated selector pair gets its own policy, in each direction.** A peer
that answers several TSi/TSr pairs negotiated several values. `childInstalledPolicies`
builds inbound and outbound policies for each pair, plus a forward policy when the
backend declares `RequiresForwardPolicy`. Linux declares it for tunnel reception:
local delivery checks `IN`, while delivery to a protected host checks `FWD`.
The forward policy has the inbound selectors, ports, template, SA id, priority,
owner and `if_id`. VPP declares no separate forward lookup because its inbound SPD
applies before routing; it still refuses a caller's explicit `SADirFwd`. That SPD
judges ESP, AH and IKE only in upstream VPP: on VPP, Ze owes the inbound cleartext
verdict itself, through the VPP patch it carries (Decisions, option B).
Transport mode does not add a forward policy.

**A packet a protected host sends towards the tunnel gets a forward entry too.**
Linux checks every forwarded packet in FWD before its OUT lookup (`ip_forward` calls
`xfrm4_policy_check` for `XFRM_POLICY_FWD`, then `xfrm4_route_forward`), and under
`unmatched discard` the XFRM backend sets the namespace FWD default to block. The
receive forward policy above matches only the remote-to-local orientation and requires
the SA's template, so without an entry of its own a cleartext packet from a protected
host meets the block default (`__xfrm_policy_check`, counted as `XfrmInNoPols`) and
never reaches the OUT policy that would protect it: a policy-based tunnel carried no
transit from the protected side under `unmatched discard`
(`TestRFC4301TransitFromIKEPortIsNotBypassed`, its positive control). RFC 4301 Section
5.1 gives that decision to the outbound lookup: "If there is a match, then process the
packet as specified by the matching cache entry, i.e., BYPASS, DISCARD, or PROTECT
using AH or ESP." So `childSendPolicies` builds, after each pair's OUT policy, an
outbound forward entry (`childOutboundForwardPolicy`): the OUT selector in FWD, an
allow that asks for no SA, owned by the peer, one rank
below the Child SA's own. It hands the packet to the OUT lookup, which still decides
it. This is strongSwan's "outbound" FWD policy (`install_policies_outbound` in
`child_sa.c`, installed with reqid 0 and so no template, at a reduced priority "as they
basically act as bypass policies for drop policies"), and the lower rank keeps the
inbound forward policy of the same tunnel first where the two overlap.

**The entry has one optional template on Linux, where strongSwan's has none.** At a hub the
forward entry of one tunnel can come before the inbound entry of another, because the two
peers have different `policy-priority` values. What the second tunnel brings for the first
then meets that forward entry. Linux refuses at an entry with no template every packet that
came out of a tunnel (`XfrmInTmplMismatch`), and looks at no later entry, so one of two
spokes could not reach the other. The XFRM backend therefore writes the template
(`forwardEntryTemplates`): optional, ESP, tunnel mode, no address, no SPI and no reqid. It
accepts a packet out of any tunnel, and one in the clear (Facts above). The rank stays. The
OUT lookup then finds the tunnel that carries the packet on, or its hold.

- **What still judges the packet.** The kernel checks it against the selectors of the SA that
  brought it before it looks at any policy (RFC 4301 Section 5.2), and Ze installs no Child SA
  on a kernel without that check (`checkXFRMStateScopeCapabilities`). A source that no selector
  of its SA names is dropped there (`XfrmInStateMismatch`).
- **Who else has such a template.** Nobody. It follows from the role, the direction and the
  action of an entry, so `SPParams` has no field for it. A delivery entry, a gate, a hold and a
  final entry have none.
- **What is lost.** A head office whose remote side holds the network of spoke A can send to
  spoke B with a source of spoke A, when spoke B has the lower `policy-priority`: the forward
  entry of spoke B answers before the inbound entry of spoke A. With one number for both
  spokes the packet is dropped (RFC4301-4.4.1-10,
  `TestHeadOfficeSendsWithTheSourceOfASpoke`).
- **Why not one late rank for every forward entry.** A head office to `0.0.0.0/0` has an
  inbound entry that also names what the LAN sends to a spoke. It would come first and drop
  that (`TestSpokeIsReachedBesideAHeadOffice`).

VPP has no forward entry and not this problem.
<!-- source: internal/component/ike/dataplane/forward_template_linux.go -- forwardEntryTemplates, asksForSA -->
<!-- test: internal/component/ike/dataplane/forward_template_linux_test.go TestForwardEntryAcceptsATunnelOrNone, TestOldForwardEntryGoesWithWhatPasses -->
<!-- test: internal/component/ike/engine/forward_entry_integration_linux_test.go TestPacketReachesATunnelThatRanksBeforeItsOwn, TestSpokeIsReachedBesideAHeadOffice, TestForwardEntryLetsNoForgedPacketIn, TestForwardEntryPassesAnICMPErrorThatFits, TestHeadOfficeSendsWithTheSourceOfASpoke -->
<!-- test: internal/component/ike/engine/forward_template_probe_integration_linux_test.go TestForwardEntryWithAnOptionalTemplatePassesWhatAnotherTunnelBrought, TestForwardEntryWithAnOptionalTemplatePassesIPv6InsideAnIPv4Tunnel -->

The entry is built only where Ze's Child SA policies answer that FWD lookup: a
tunnel-mode Child SA on a backend that declares `RequiresForwardPolicy`, at if_id 0.
A Child SA bound to an XFRM interface gets none, because a packet routed into the
interface is checked in FWD at if_id 0, where `xfrmInterfaceExemptions` admits it
under `unmatched discard`. A pair whose two sides are equal (0.0.0.0/0 to 0.0.0.0/0)
gets none either: the kernel tells policies apart by selector, direction and if_id,
never by action or priority, so the entry would replace that pair's inbound forward
policy (`appendChildOutboundForwardPolicy`). The ownership ledger records the entry's
owner although it asks for no SA (`ownedEntry`, `dataplane/policy_owner.go`). Where
another peer's forward PROTECT policy has the same selector, that policy is the one in
the kernel and this entry waits behind it, whichever came first. Neither peer's removal
deletes what the other has
([One selector and several entries](#one-selector-and-several-entries)). Install puts it after OUT and teardown removes it before OUT
(`removeChildSAOutgoing`), so no forwarded packet is admitted while OUT does not
protect it. MOBIKE does not move it (`childMigratedPolicies`): it names no endpoint.
`TestChildOutboundForwardPolicyAdmitsProtectedHostTransit` and
`TestChildOutboundForwardPolicyBuiltOnlyForPolicyBasedTunnels` prove the entry and its
absences; the packet test above observes it on the wire.

**A decrypted packet forwarded to a protected host gets a delivery entry.** Linux
also runs an OUT lookup on every forwarded packet (`__xfrm_route_forward`), the
decrypted ones included. Only the catch-all matched their remote-to-local
orientation, and under `unmatched discard` it is BLOCK, so a packet that had passed
its FWD PROTECT check was dropped as `XfrmOutPolBlock`: a policy-based gateway
delivered nothing from the tunnel to the hosts behind it in the default
configuration, and the packet tests worked around it with an operator out bypass
(`runICMPForwarding`). RFC 4301 Section 5.2's check, "Then match the packet against
the inbound selectors identified by the SAD entry to verify that the received packet
is appropriate for the SA via which it was received", is that packet's verdict;
Section 5.1's outbound steps cover "traffic entering the implementation via a
protected interface and exiting via an unprotected interface", which it is not. So
`childSendPolicies` ends each pair with a delivery entry (`appendChildDeliveryPolicy`):
the inbound selectors in OUT, a template-free allow behind every hold whatever the
priority of the peer (["The holds"](#the-holds)), under the same conditions as the outbound forward entry, skipped where it would carry the
kernel identity of the pair's OUT PROTECT policy, owned in the ledger, removed with the
send path and not migrated. It admits nothing the FWD check refused: a cleartext packet
from the unprotected side with a remote source matches the FWD PROTECT policy first and
is refused as `XfrmInTmplMismatch`. A packet this node originates has no FWD check, so
one whose source is inside the remote selector and whose destination is inside the
local selector now leaves in clear towards the protected side instead of meeting the
catch-all; with a remote selector of 0.0.0.0/0 that is every packet Ze itself sends to
the local selector that no higher-ranked entry decides.
`TestRFC4301DecryptedTransitReachesProtectedHostUnderDiscard` observes both halves.

One half of forwarded traffic still stays with the OUT catch-all under
`unmatched discard`: a forwarded ICMP error from a protected host meets it before
`xfrm_out_fwd_icmp` can map it to the return SA, and is dropped there unless an
operator entry passes it (the ICMP section below). The delivery entry carries the
Child SA's own protocol, so it passes an ICMP error towards a protected host only when
the Child SA's selector is any-protocol.

<!-- source: internal/component/ike/engine/child.go -- childSendPolicies, appendChildOutboundForwardPolicies, appendChildOutboundForwardPolicy, childOutboundForwardPolicy, appendChildDeliveryPolicies, appendChildDeliveryPolicy, childMigratedPolicies, removeChildSAOutgoing -->
<!-- source: internal/component/ike/engine/rfc4301_transit_delivery_integration_linux_test.go -- TestRFC4301DecryptedTransitReachesProtectedHostUnderDiscard -->
<!-- source: internal/component/ike/dataplane/policy_owner.go -- ownedEntry -->
<!-- source: internal/component/ike/engine/child_forward_policy_test.go -- TestChildOutboundForwardPolicyAdmitsProtectedHostTransit, TestChildOutboundForwardPolicyBuiltOnlyForPolicyBasedTunnels -->



RFC 4301 Section 5.2 says: "Then match the packet against the inbound selectors
identified by the SAD entry to verify that the received packet is appropriate for
the SA via which it was received." Linux's separate transit lookup is part of
that check, not permission to bypass it. Missing it drops a decrypted tunnel
packet as `XfrmInNoPols`, even when both SAs and the protected routes exist.

`installChildSA` records the backend's requirement before claiming selectors.
The same complete policy set reaches installation, rollback, cross-peer ownership
and MOBIKE; incoming teardown removes both receive directions. A rekey keeps
shared policies until the last Child SA using their selectors retires.
`TestChildTunnelForwardsProtectedHostTraffic` exercises kernel forwarding after a
refused rekey, a deliberately removed forward policy and restoration; the
lifecycle and migration tests beside it cover ownership and cleanup.

RFC 7296 Section 2.8 says: "To rekey a Child SA within an existing IKE SA, create a
new, equivalent SA (see Section 2.17 below), and when the new one is established,
delete the old one." A failed replacement must not delete its predecessor's
shared policies. `newRekeyedChild` carries the predecessor only until the install
attempt consumes it, including selector refusal, unsupported and no-dataplane
exits. On policy failure, `rollbackChildPolicies` restores shared entries to the
old selectors, templates and owner, and removes only genuinely new entries.
An unsuccessful restoration is an explicit error and marks the predecessor
degraded without releasing its selector claim. Its initial-install ownership
stays immutable: a separate atomic restoration-failure fact feeds the concurrent
metrics reader. A subsequent refused rekey still restores that predecessor's
policies rather than treating them as unowned. The health failure stays latched
until a successful replacement publishes a new Child.

A new entry that rollback cannot remove remains in both the SPD ledger and the
stranded-selector registry for the existing removal retry. Re-establishment
adopts same-owner stranded entries only after installation succeeds.
`beginInstall` through `finishInstall` holds the registry's retry exclusion, but
not its map lock, across dataplane writes. A failed, unsupported or
control-plane-only attempt leaves the old stranded reservation retryable.
<!-- source: internal/component/ike/engine/child.go -- rollbackChildPolicies, installChildSA, installChildTolerant -->
<!-- source: internal/component/ike/engine/rekey.go -- newRekeyedChild -->
<!-- source: internal/component/ike/engine/inner_selectors.go -- beginInstall, finishInstall -->
<!-- source: internal/component/ike/engine/metrics.go -- espInstalled -->

XFRM resolves each policy to the state through its template, VPP through the SAD
id. A pair's two halves each carry a protocol, and a packet matches the pair only
when it matches both, so the policy carries their intersection: TSi "any" with
TSr TCP installs TCP.
<!-- source: internal/component/ike/engine/child.go -- childInstalledPolicies, childReceivePolicies -->
<!-- source: internal/component/ike/engine/child_forward_policy_linux_test.go -- TestChildTunnelForwardsProtectedHostTraffic -->

**A port-scoped operator bypass that forwarded traffic can match is refused at
commit on a kernel whose forward path does not perform the stateful fragment
check.** Thomas decided this on 2026-11-20 ("refusal until done"), in place of a
notice at commit. The forward path performs the check on a kernel whose receipt
carries capability bit 3: while any policy with a protocol or port selector holds
a guard reference (`xfrm_policy_hold_fragment_guard`, which covers template-free
BYPASS policies in FWD), K3's `xfrm4_fragment_gather` and `xfrm6_fragment_gather`
reassemble every fragment at PRE_ROUTING, ahead of `ip_forward`'s FWD check, so the
check reads the ports of the whole datagram and a fragment of no complete datagram
stays queued until it expires. There the engine projects the port-scoped bypass
onto FWD (`spdEntryHasTransit`, "Transit traffic" below) and nothing is refused.
The dataplane answers the question through `dataplane.ForwardFragmentGatherer`:
the XFRM backend reads bit 3 from a fresh receipt and keeps its first answer, since
the bit is fixed for the kernel's boot and install, replacement and removal must
derive one policy set; a receipt it cannot read is an error, never "does not
gather". On any other kernel no port-scoped bypass reaches the forward lookup, so
such an entry bypasses nothing Ze forwards, and the refusal binds a dataplane whose
`RequiresForwardPolicy` answers true (XFRM). It spares three cases where the entry
does what it says: no dataplane is loaded; the dataplane applies its inbound SPD
before routing (VPP); the local prefix is one address the default network instance holds, because
traffic to and from Ze is reassembled before the inbound check and is classified
before it is fragmented on output. An unreadable gathering answer refuses, naming
the read failure. The refusal's fix names both routes: the any-port form, and the
build of Ze's runtime kernel (`dataplane.RuntimeKernelBuildFix`). A start never
refuses the IPsec block (owner decision 3 (a) of 2026-11-19), so the start installs
the entry for Ze's own traffic, logs it at Error, and the `ipsec-spd-forward-bypass`
doctor check reports it, judged on the addresses the host holds when it runs.

<!-- source: internal/component/ike/engine/spd_forward_bypass.go -- spdForwardBypassRefusals, verifyForwardBypass, warnForwardBypassAtStart, answerSPDForwardBypass -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdEntryHasTransit, spdForwardGathers -->
<!-- source: internal/component/ike/dataplane/forward_fragments.go -- ForwardFragmentGatherer, RuntimeKernelBuildFix -->
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_linux.go -- GathersForwardFragments -->
<!-- source: deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch -- xfrm_policy_hold_fragment_guard -->
<!-- test: internal/component/ike/engine/rfc4301_spd_forward_bypass_test.go TestPortScopedBypassForwardPathFollowsFragmentGathering -->
<!-- test: internal/component/ike/dataplane/forward_fragments_linux_test.go TestXFRMGathersForwardFragmentsReadsCapabilityBit3 -->
<!-- source: internal/component/ike/engine/register.go -- OnConfigVerify -->
<!-- source: deploy/kernel/runtime/patches/0005-xfrm-fragment-guard.patch -- xfrm4_fragment_gather, xfrm6_fragment_gather -->

**TSi and TSr are read as every combination of their entries.** RFC 7296 Section
3.13: "a packet matches a given TSi/TSr if it matches at least one of the individual
selectors in TSi, and at least one of the individual selectors in TSr." So an answer
TSi {A}, TSr {C, D} negotiates A-C and A-D, and Ze installs both (`answerPairs`,
`crossPairs`); entry i is never paired with entry i alone. A packet carries one protocol
and one address family, so `crossPairs` leaves out a combination whose protocols are
disjoint or that pairs an IPv4 selector with an IPv6 one: it matches no packet. A
dual-stack list of one IPv4 entry and one IPv6 entry already holds every combination of
its entries (`sameFamily`). A payload pair can therefore
state only a selector set that is every combination of its own entries, and
`pairsToWire` refuses any other set rather than offer or answer combinations the set
does not hold. Three places follow from it. The responder walks every combination of
the proposal against policy, and `acceptablePairs` refuses a combination of disjoint
protocols or of an IPv4 and an IPv6 selector, even from a peer with no configured
`traffic-selector`, whose policy otherwise accepts the proposal whole. A proposal that
holds only such combinations, such as TSi {10.0.0.0/8} with TSr {2001:db8::/32}, is
answered TS_UNACCEPTABLE (RFC 7296 Section 2.9). `closedSubset` then keeps, first choice first, the
largest set of acceptable pairs whose every combination is acceptable and that installs
at most `answerPairsMax` policies: a policy of (A, C) and (B, D) answers the proposal
TSi {A, B}, TSr {C, D} with A-C alone, because answering both would hand the peer A-D
and B-C. The initiator refuses an answer whose combinations leave its proposal. And a
configured `traffic-selector` list that is not every combination of its local and
remote selectors, such as (A, C) with (B, D), "cannot be negotiated as a single Child
SA pair" (Section 3.13), so `ze config verify` refuses it
(`validateSelectorCombinations`, `engine/config.go`) and names the missing combination.

**The initiator installs the answer exactly, or refuses it.** The responder's TS
payloads are the negotiated values (RFC 4301 Section 4.4.2), so
`recordInitiatorSelectorsIn` reads them through `answerSelectors`, never through the
responder's narrowing `wireToSelectors`. An answered address range that is not one
prefix becomes the exact set of prefixes tiling it (`rangePrefixes`), one pair each,
and an answer expanding past `answerPairsMax` (64) policies is refused. The same
64-pair constant lives in `ipsec.MaxPeerTrafficSelectorPairs`
(`internal/component/ike/ipsec/policy_group.go`) and is aliased by
`answerPairsMax` so the parser enforces the 64-pair budget on every configured
peer (including `@group` expansions and literal-only lists) before materializing
oversized cross products or calling `validateSelectorCombinations`, with no
reverse import from `ipsec` into `engine`. A port range
other than any port, one port or OPAQUE is refused: a negotiated pair installs one
policy per direction, whose selector the engine builds as every port or exactly one
(`selectorPort`), and VPP (`vppPortRange`) programs nothing else. XFRM
(`xfrmSelectorPort`) could carry a block aligned on a power of two, but
`tcp/1024-65535`, which strongSwan answers for such a policy, is six such blocks and
no single selector. A pair
neither dataplane can program (an OPAQUE port) refuses the whole answer rather than
being dropped. A refusal is TS_UNACCEPTABLE on IKE_AUTH, a deleted pair on a creation,
and a Delete for the new pair on a rekey. The responder installs what it answers
(`narrowChildSelectorsIn` sets `NegotiatedPairs`, which both `pairsToWire` and the
policies read), so its narrowing is never a gap between the ends.

**Protocol and port meaning is checked before narrowing and again before
encoding.** `PortSelector.ValidForProtocol` shares the protocol classification
with operator SPD validation. Undefined-port protocols, including protocol zero,
GRE and ESP, require ANY ports. A received specific port under protocol zero is
refused before intersection with a TCP policy can hide its invalid encoding.
`ProgrammableForProtocol` also refuses DCCP-specific ports: DCCP defines ports,
but Linux `xfrm_flowi_sport` and `xfrm_flowi_dport` omit them. UDP-Lite ports are
supported by Linux. The VPP matcher compares ports only for TCP, UDP and SCTP,
so its backend refuses constrained UDP-Lite and MH selectors.

For MH protocol 135, RFC 7296 Section 3.13.1 carries the Type in the high octet
of the IKE port value and requires a zero low octet. Type 5 has wire value 1280;
the encoder preserves that value. Raw policy projection converts it to the
bare Type 5, but that is insufficient: Linux 7.3 `decode_session6` does not
populate the received MH Type read by `xfrm_flowi_sport`. The actual
Child/backend guest probe delivered ANY Types 5/7 on both IN and FWD, while a
correctly projected exact Type 5 policy dropped matching Type 5 on both paths.

`ProgrammableForProtocol` therefore refuses constrained MH. Config verify and
both negotiation roles use that decision, and `checkChildPolicyPairs` rejects
a direct constructor or rekey before any selector claim, retry or dataplane
mutation. An empty policy set must never turn that refusal into a successful
SA install. ANY MH remains usable. Exact Type classification stays owed in
`plan/post-release/kernel/spec-xfrm-ipv6-mh-selector.md`; this is a missing
feature, not an RFC exclusion or a full-selector-support claim.

<!-- source: internal/component/ike/ipsec/traffic_selector.go -- ValidForProtocol, ProgrammableForProtocol, parseTrafficSelectors -->
<!-- source: internal/component/ike/ipsec/policy_group.go -- MaxPeerTrafficSelectorPairs -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- answerPairsMax, acceptablePairs, wireToSelectors, answerSelectors, selectorsToWire -->

**TSi and TSr wire counts (1 to 255) and buffer capacity are preflighted before
any byte is written.** RFC 7296 Section 3.13 encodes the selector count in one
octet and requires at least one selector per payload, distinct from Ze's 64-pair
peer budget. `PayloadTS.Validate` refuses 0 or more than 255 selectors and any
payload exceeding the 16-bit generic payload length. `PayloadTS.CheckedWriteTo`,
`ValidatePayloadChain`, `checkedWritePayloadChain`, `Message.CheckedWriteTo`,
and `buildEncryptedMessageEx` preflight all counts, payload lengths, and
remaining buffer capacity before touching the output buffer, so an oversized
proposal or rekey fails with an error and never sends a truncated or wrapped
payload. The unchecked `PayloadTS.WriteTo` and `Message.WriteTo` run the same
preflight and return 0 without mutating the buffer when invalid.

<!-- source: internal/component/ike/wire/payload_ts.go -- PayloadTS.Validate, PayloadTS.CheckedWriteTo, PayloadTS.WriteTo -->
<!-- source: internal/component/ike/wire/message.go -- ValidatePayloadChain, checkedWritePayloadChain, Message.WriteTo, Message.CheckedWriteTo -->
<!-- source: internal/component/ike/engine/auth.go -- buildEncryptedMessageEx -->
<!-- source: internal/component/ike/engine/child.go -- childPairPolicy -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppICMPSelectorError -->

**An IKE_AUTH response that accepts a Child SA without naming its traffic is
refused.** RFC 7296 Section 2.9: "Two TS payloads appear in each of the messages in
the exchange that creates a Child SA pair." A response carrying SAr2 and no TSi or no
TSr negotiated no selector at all.
`adoptAuthResponseNegotiation` deletes the IKE SA with INVALID_SYNTAX and logs
`childResponseFixNoTS`, rather than install the Child SA with host-to-host selectors
for every protocol and port, which is wider than the pairs Ze proposed. A response
with no SAr2 (an EAP round, a childless answer) carries no selector and is not
refused for it.

**A transport-mode Child SA carries exactly one pair.** An XFRM state holds one
selector, and a selector that covers several pairs admits a decrypted packet in no
pair (Linux limitation `LL-XFRM-STATE-ONE-SELECTOR`,
`docs/architecture/linux-limitations.md`): RFC 4301 Section 5.2 requires such a
packet to be discarded. Both negotiation ends therefore keep one pair. The
responder narrows a transport-mode answer to its first pair
(`oneTransportPair`, `narrowChildSelectorsIn`), which RFC 7296 Section 2.9 permits
("the responder arbitrarily chooses one of them") and which keeps the initiator's
first choice the same section requires. The initiator refuses a transport-mode
answer of several pairs (`recordInitiatorSelectorsIn`, `errTSTransportPairs`), on
IKE_AUTH through its `recordInitiatorSelectors` wrapper and on every CREATE_CHILD_SA
and rekey directly: the IKE_AUTH path deletes the SA with TS_UNACCEPTABLE, a CREATE_CHILD_SA creation
deletes the pair and names the fix (`childResponseFixTransportPairs`), and a refused
rekey keeps the Child SA in use. `inboundStateSelector` then copies
the one inbound policy into the state, and refuses a transport-mode Child SA of
several pairs as a Ze defect rather than widen it. Tunnel mode keeps every pair,
and supplies an additional inbound state selector only when that set is exactly
representable by one concrete same-family pair on a declaring backend.
The interop scenario
`responder-two-subnets` has strongSwan propose two subnets in one Child SA and
reads both kernels: each must hold exactly the two ESP policy pairs.
`initiator-answer-one-local-two-remote` turns the roles round: Ze proposes one local
and two remote subnets, strongSwan answers one TSi and two TSr selectors, and both
kernels must again hold both pairs (RFC 7296 Section 3.13). MOBIKE migration moves tunnel-mode SAs only (the
migration refuses a non-tunnel template), and it carries the old state selector
unchanged. The kernel probes are in
`internal/component/ike/engine/rfc4301_sad_selector_linux_test.go`.

**Two SAs are refused before they reach the kernel.** `xfrmStateFromParams` builds no
state for an SPI of zero, which RFC 4303 Section 2.1 reserves and forbids on the wire,
so a peer that proposes SPI 0 fails the Child SA install rather than getting an
outbound SA that sends it. It also refuses a tunnel-mode SA whose tunnel header
addresses mix IPv4 and IPv6 (RFC 4301 Section 4.4.2.1). Each RFC 4301 Section 4.4.2.1
SAD data item Ze installs is asserted one item at a time in
`internal/component/ike/dataplane/rfc4301_sad_items_linux_test.go`.

<!-- source: internal/component/ike/engine/child.go -- installChildSA, childPolicies, inboundStateSelector -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowChildSelectors, narrowChildSelectorsIn, oneTransportPair, recordInitiatorSelectors, recordInitiatorSelectorsIn, answerSelectors, answerPairs, rangePrefixes, crossPairs, closedSubset, pairsToWire -->
<!-- source: internal/component/ike/engine/config.go -- validateSelectorCombinations -->
<!-- source: internal/component/ike/engine/transport_mode.go -- adoptAuthResponseNegotiation -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmStateFromParams, xfrmSADirFromParams -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppSAFlags -->

**Every SA Ze installs for one direction carries that direction in the kernel.**
`SAParams.Dir` reaches the kernel as `XFRMA_SA_DIR` (Linux 6.10 and later; Ze's
kernel is 7.4), so `show vpn ipsec` reports the direction the kernel enforces
rather than the engine's belief, and the kernel drops a packet that meets an SA
of the wrong direction. A state Ze uses in both directions (the RFC 4552 OSPFv3
wildcard SA) keeps the zero `Dir` and is installed without one, and an older
kernel ignores the attribute and reads back no direction. An outbound SA
carries no anti-replay window: RFC 4301 Section 4.4.2.1 defines the window as
"used to determine whether an inbound AH or ESP packet is a replay", and
`verify_newsa_info` (`net/xfrm/xfrm_user.c`) refuses "Replay window should be 0
for output SA". `xfrmStateFromParams` refuses that shape before the kernel, as
a Ze defect, and so does a `Dir` of `SADirFwd`, which names a policy and never a
state. The other flags the kernel refuses per direction already ride one side
only: the ICMP error check on the inbound state, DF and outer DSCP on the
outbound one. On VPP the outbound SA, with no window, carries no
`USE_ANTI_REPLAY` flag, and the sender loses nothing: VPP v26.06 refuses a
cycled sequence counter on every outbound SA whatever the flag (`esp_seq_advance`,
`src/vnet/ipsec/esp.h`), which is the sender's check RFC 4303 Section 3.3.3 names.

**Both dataplanes program and read back ESN from the negotiated wire state.**
`installChildDataplane` copies `ChildSA.ESN` into `SAParams.ESN` on both the
inbound (`SADirIn`, `ReplayWin: 64`) and outbound (`SADirOut`, `ReplayWin: 0`)
Child SA halves (RFC 4303 Section 2.2.1 and Section 3.3.3). On Linux XFRM,
`xfrmStateFromParams` sets `netlink.XfrmState.ESN` from `SAParams.ESN`, and
`saInfoFromState` reads `XFRM_STATE_ESN` back into `SAInfo.ESN`. On VPP,
`vppSAFlags` sets `ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN` when `SAParams.ESN`
is true, and it leaves `USE_ANTI_REPLAY` clear on outbound SAs. `saInfoFromVPP`
decodes `IPSEC_API_SAD_FLAG_USE_ESN` back into `SAInfo.ESN`.
<!-- source: internal/component/ike/dataplane/dataplane.go -- SAParams, SAInfo -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmStateFromParams, saInfoFromState -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppSAFlags -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- saInfoFromVPP -->
<!-- source: internal/component/ike/engine/child.go -- ChildSA, installChildDataplane -->

**A forwarded ICMP error that arrived on a Child SA is judged by its payload
past every FWD policy an operator bypass projects, and past no OUT policy.**
Thomas decided both on 2026-11-20, for K1 capability bit 7. First, the flag that
asks for the payload check (`XFRM_POLICY_ICMP`, `SPParams.ICMPErrorPayload`)
stays on FWD policies only, never on an OUT gate: on an OUT allow the stock
`icmp_route_lookup` reversed lookup would accept a flagged policy and source an
error this node sends from the far end's address. Second, the FWD decision of an
operator `in` or `both` bypass carries the flag too, as the FWD transit gate
does, because it can match such an error by the error's own headers. The error
is then judged by `xfrm_in_fwd_icmp`'s payload policy, as RFC 4301 Section 5.2
step 4 requires: "Then match the packet against the inbound selectors identified
by the SAD entry to verify that the received packet is appropriate for the SA via
which it was received." A discard's FWD decision does not carry the flag, since
the kernel acts on it for an ALLOW only. "Transit traffic" below has the
mechanism.
<!-- source: internal/component/ike/engine/spd_policy.go -- spdTransitPolicies -->

**The fragment forgery scenario targets an operator port-scoped bypass.**
Thomas decided this on 2026-11-20. The `bypass-fragment-forgery` scenario was
written against the node-wide IKE bypass, which no longer exists: Ze's IKE
exchange is exempt on its own IKE sockets. The scenario now runs an operator
port-scoped BYPASS on Ze's kernel, in a lab with K1 and K3, and proves that K3's
reassembly defeats forged fragments on the forward path, where Ze projects such
a bypass when the kernel advertises capability bit 3.

**An operator SPD entry on VPP binds to every interface Ze's SPD is attached
to.** Thomas decided this on 2026-11-20. It is the same node-wide meaning the
entry has on XFRM. The next decision names the interface that SPD is attached
to.

**On VPP, Ze's one SPD is bound to the interface `vpn ipsec interface` names.**
Thomas decided this on 2026-11-20, in his words "reuse the existing IPsec WAN
interface leaf", the leaf that already gives peers their local address. Its name
is resolved to a VPP sw_if_index with `iface.ResolveVPPIndex`, the resolver the
VPP FIB and static-route backends use, and Child SA policies and operator entries
both land in that SPD. Two alternatives were set aside: a route lookup toward each
Child SA's peer (`iface.RouteLookup`), which handles several WANs but moves the
SPD whenever routing changes, and strongSwan's VPP plugin approach, binding to the
interface that holds the local address, which breaks when that address is on a
loopback. XFRM is unchanged: its SPD is node-wide and IKE leaves `SPParams.IfIndex`
0 there, so the VPP interface does not travel in that field, which the XFRM backend
reads as `sel.ifindex` and `childStateScope` copies into the SA state scope. The
same day Thomas chose to build this interface model rather than refuse operator
entries on VPP until it exists. Implemented under `spec-ipsec-vpp-policy-interface`
(`SetPolicyInterface`, `vppPolicyInterface`, `verifyPolicyInterface`,
`applyPolicyInterface`, `reconcileSPDPolicies`, "SPD dispositions" below);
operator selection via `vpn ipsec backend vpp` (under `ze_vpp`,
with `ze.test.ike.dataplane` retained as a private test override) landed in
`spec-ipsec-dataplane-selector`.
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- SetPolicyInterface, BindPolicyInterface, vppPolicyInterface -->
<!-- test: internal/component/ike/dataplane/vpp_final_entry_bind_test.go TestVPPFinalEntryPrecedesTheBind, TestVPPRefusedFinalEntryAtCommitAndAtStart, TestVPPUndoKeepsTheFinalEntriesWhileBound, TestVPPFinalEntryIsNotAddedTwice, TestVPPReplayInstallsTheFinalEntryFirst -->
<!-- source: internal/component/ike/engine/config_verify_commit.go -- verifyPolicyInterface -->
<!-- source: internal/component/ike/engine/apply.go -- applyPolicyInterface -->

**On VPP, Ze itself discards inbound cleartext that matches an inbound PROTECT or
DISCARD entry; the inbound ACL Thomas ruled for it is unworkable as stated.**
Thomas decided on 2026-11-20 (option 3a) that Ze meets this itself, through an
inbound ACL it derives on the IPsec WAN interface. RFC 4301 Section 5.2 step 3b
requires the discard ("If there is a match and the packet is to be discarded or
bypassed, do so."), and VPP's SPD does not perform it: on a real VPP v26.06,
cleartext matching an inbound PROTECT, DISCARD or BYPASS entry on a bound
interface was forwarded unjudged, because `ipsec4-input-feature` examines only
ESP, AH and IKE's UDP ports (measured in `spec-ipsec-vpp-policy-interface` on
2026-11-20; see `## Facts` above and `docs/architecture/testing/interop.md`). The ruling derives the ACL from those inbound entries
on the interface `vpn ipsec interface` names, the one its VPP SPD is bound to (the
decision above), to share one owner with the VPP firewall backend
(`internal/plugins/firewall/vpp`), which writes an interface's whole ACL vector with
`ACLInterfaceSetACLList` (`docs/architecture/firewall/fw-6-firewall-vpp.md`). Two
alternatives were set aside: keeping VPP IPsec unselectable until such enforcement
exists, and VPP's route-based mode (an ipip tunnel with `tunnel protect`), which
brings no RFC 4301 inbound policy either. **The mechanism was found unworkable as
stated on 2026-11-20, and Thomas decided option B below instead:** in VPP's SPD mode the
packet ESP decryption yields re-enters `ip4-unicast` on the WAN interface with its
receive interface unchanged and no decrypted flag (`esp_decrypt.c`, v26.06), so an
input ACL that denies a PROTECT selector also drops the tunnel traffic that entry
protects. The outcome owed is unchanged: cleartext matching an inbound PROTECT or
DISCARD entry is dropped, BYPASS passes, and ESP, IKE and decrypted tunnel traffic
are unaffected. `spec-ipsec-vpp-policy-interface` (closed), the ESP dual-form proof
(`spec-ipsec-vpp-dual-form-proof`, closed), and the operator dataplane selector
(`spec-ipsec-dataplane-selector`, landed under `ze_vpp`) were initially
deferred on 2026-11-20; on 2026-12-30 Thomas ruled that the first release
supports both the Linux kernel and VPP dataplanes (`3c5ba4d6da`,
`ai/META-DECISIONS.md`). The design rulings on this page stand;
`spec-ipsec-vpp-policy-interface` implemented the outcome via VPP patches `0106`
and `0109` below.

**On VPP, the inbound cleartext verdict comes from a patch to VPP that Ze
carries: decryption marks the packet, and IPsec input judges unmarked cleartext
against the SPD.** Thomas decided this on 2026-11-20 (option B of the
alternatives above), and it replaces the 3a ACL, which stays recorded above
as history. The option he answered "B" to reads: "Patch VPP, one more next to the 14 Ze already
carries. Decryption marks the packet; IPsec input then judges unmarked
cleartext against the SPD: drop on protect or discard, pass on bypass. This is
RFC 4301's own model, done where VPP actually knows what was decrypted." The
earlier rulings stand: one Ze SPD per VPP backend, bound to the `vpn ipsec
interface` WAN interface, and the VPP firewall backend stays the only owner of
interface ACLs, so IPsec writes no ACL. The patches are
`third_party/vpp-patches-v26.06/0106-ipsec-judge-unprotected-inbound-traffic.patch`
and `third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch`
(Apache-2.0, against VPP v26.06; `third_party/vpp-patches-v26.06/README.md`).
The policy-mode `esp4/esp6/ah4/ah6-decrypt` nodes set a new buffer flag,
`VNET_BUFFER_F_IPSEC_DECRYPTED`, on the packet they hand back to IP input on
the receiving interface. `ipsec4-input-feature` and `ipsec6-input-feature` read
and clear it on every packet, pass a marked one, and match an unmarked packet
that is not ESP, AH or IKE over the BYPASS and DISCARD entries and the
selectors of the PROTECT entries, highest priority first: BYPASS passes,
DISCARD and PROTECT drop, each with its own counter, and no match passes as
before, because Ze's catch-all discard is an entry of its own. Patch `0109`
further enforces L4 protocol and port matching on inbound BYPASS and DISCARD
entries in priority order (DISCARD wins ties), classifies RFC 3948 UDP 4500
packets (NAT-T keepalive and zero-marker IKE vs non-zero-SPI ESP-in-UDP), and
excludes BYPASS and DISCARD from `ipsec4_in_spd_hash_tbl`. The real-VPP
deployment run boots VPP built with the patches (`./le build vpp deployment`,
loaded from the image cache, never built by the run) and its cleartext and AC-10
proof (`docs/architecture/testing/interop.md`, "Real VPP IPsec, cleartext, and
AC-10 inbound proof") verifies all 14 frames green on the patched image and red
at the PROTECT cleartext frame on upstream VPP v26.06 (implemented under
`spec-ipsec-vpp-policy-interface`).

**A catch-all that fails to install at boot follows the start-up rule.** Thomas
decided this on 2026-11-20: owner decision 3 of 2026-11-19 (install what it can,
log at Error, `ze doctor` reports, start-up never refuses the IPsec block) also
covers the catch-all. The doctor finding states that the default discard is not
in force. The start installs the catch-all through `installUnmatchedAtStart`,
which tries every entry and keeps each one the dataplane accepts; `assertUnmatched`
logs the refusal at Error, records no discard in force, and the `ipsec-spd-install`
check reports it under `doctor-ipsec-spd-catch-all-missing` with the dataplane's
answer and the restart for this process (`spdInstallFixRestart`, worded by `privilege.RestartRemedy`: systemctl only under ze.service, the stop-and-start steps otherwise). The final entry of a bound XFRM interface follows
the same rule: `recordInterfaceCatchAllAtStart` logs and records each interface
whose catch-all the backend refused, under the same code, the finding saying that
interface's default discard is not in force, and no exemption hands it traffic. An
exemption the backend refuses fails no apply: it is recorded per interface
(`interfaceExemptionRefused`) and reported under `doctor-ipsec-spd-exemption-missing`
until an install pass places it, because until then the traffic routed into that
interface meets the DISCARD catch-all. A reload still refuses a catch-all it cannot install (`installUnmatched`,
`installXFRMInterfaceEntries`), and a start with no dataplane loaded is still
refused, because nothing can hold any entry.

The refusal of a start does not last until a restart: the address
worker tries the node-wide catch-all and each refused interface's own again every
10 seconds, until the kernel takes them (decided 2026-12-29). The discard of the
node-wide catch-all is held back while an operator entry of the running
configuration is missing. On VPP an address event installs it too, under the same hold. The timer, the hold and
the records are in
[ipsec-7](ipsec-7-ikev2-engine.md#the-timer-for-a-refused-final-spd-entry).
<!-- source: internal/component/ike/engine/final_entry_retry.go -- finalEntryRetryDue, retryRefusedFinalEntries, missingRunningEntry -->
<!-- test: internal/component/ike/engine/final_entry_retry_kernel_linux_test.go TestFinalEntryRetryInstallsAgainstTheKernel -->
<!-- source: internal/component/ike/engine/apply.go -- assertUnmatched -->
<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- recordInterfaceCatchAllAtStart -->
<!-- source: internal/component/ike/engine/unmatched.go -- installUnmatchedAtStart -->
<!-- source: internal/component/ike/engine/doctor_spd_install.go -- answerSPDInstall -->

**The XFRM interface id comes from the interface the peer's `vti { bind }` names.**
`resolveIfID` reads the if_id of that xfrm interface through the iface component
(`GetXFRMInfo`) when the first Child SA is created, on both roles. A peer with no
binding installs its SA with if_id 0, policy-based. A binding that names no xfrm
interface, or one whose if_id is 0, fails the Child SA with an error naming the
interface, so a misspelled binding is a refused tunnel rather than a tunnel that
silently installs unbound (that was the failure until 2026-09-16: `SiteToSitePeer.IfID`
was never assigned, so every bound peer installed with if_id 0). `show mtu` sizes a
tunnel by that if_id, which is how it finds the interface whose MTU it reports.

<!-- source: internal/component/ike/engine/established.go -- resolveIfID -->

**Ze's SPD and SAs have fixed numbers in VPP.** VPP gives neither a name, and lets its
client choose the number (`## Facts`, rows of 2027-01-01), so the number says whose they
are. They are declared once, and stay the same in later releases, because the next ze can
be another release beside the same VPP.

| What | Number |
|------|--------|
| Ze's SPD | 1000000000 (`VPPSPDID`) |
| Ze's SAs | 1000000000 to 1999999999 (`VPPSADIDFirst`, `VPPSADIDLast`) |

The first SA takes the number above the highest one of the range that VPP holds
(`firstFreeSadID`, through `IpsecSaV3Dump`), or the first of the range, and Ze counts up
from there. After the last one Ze refuses the SA. An SPD with Ze's number that VPP holds
already is one that Ze takes over ("The rules that outlive ze" below). One that appears
after Ze looked makes VPP refuse the add. Ze then adds nothing to it, reports
`doctor-ipsec-spd-interface-conflict` (`vppSPDHeldError`), and takes it over at its next try.
<!-- source: internal/component/ike/dataplane/vpp_numbers.go -- VPPSPDID, VPPSADIDFirst, VPPSADIDLast -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppBackend.ensureSPDCreated, vppSPDHeldError, vppAnswered -->
<!-- test: internal/component/ike/dataplane/vpp_numbers_test.go TestZesNumbersInVPP, TestVPPHeldSPDIsAConflict, TestVPPUnconfirmedSPDIsTakenBack -->

The VPP backend uses the vendored, generated GoVPP IPsec API types. Public SAD and SPD readback live in
`vpp_readback.go` (`ListSAs` via `IpsecSaV5Dump` plus `/net/ipsec/sa` counters
from `vpp.IPsecSACountersForGeneration`, and `ListPolicies` via `IpsecSpdsDump`
and `IpsecSpdDump`; see [`ipsec-dataplane-inspection.md`](ipsec-dataplane-inspection.md)).
<!-- source: internal/component/ike/dataplane/vpp.go -- firstFreeSadID -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- ListSAs, ListPolicies -->
<!-- source: internal/component/vpp/runtime_stats_ipsec.go -- IPsecSACountersForGeneration -->

## Vendored netlink library patch

The pinned `github.com/vishvananda/netlink` release lacks these XFRM
corrections (Linux limitation `LL-NETLINK-XFRM-DECODE`,
`docs/architecture/linux-limitations.md`). Ze records them as an ordered
series, one file per change, in `internal/le/vendorpatch/patches/netlink-xfrm-*.patch`,
applied in file-name order. Each file's leading text names the patches it needs.
`netlink-xfrm-90-state-extra-attributes.patch` carries the generic hook through
which Ze sends and reads its private kernel attribute, and sorts last:

- The state reader decodes `XFRMA_REPLAY_ESN_VAL`, restores the replay window,
  and reports the `XFRM_STATE_ESN` flag.
  Patch: `netlink-xfrm-01-state-readback-esn-replay.patch`.
- The state reader refuses a message shorter than `struct xfrm_usersa_info`
  before it reads the header. Patch: `netlink-xfrm-05-state-truncated-header.patch`.
- The state writer uses `XFRMA_REPLAY_ESN_VAL` for replay windows of more than 32. It
  sets `XFRM_STATE_ESN` only when the SA uses extended sequence numbers.
  Patch: `netlink-xfrm-02-state-replay-window-above-32.patch`.
- The policy writer copies the selector family into any template that carries no
  destination, which in ze is every transport-mode template. An explicit
  destination still determines the template family.
  Patch: `netlink-xfrm-03-template-family-no-destination.patch`.
- The selector writer takes its family from a valid destination prefix's mask
  width, or from the source prefix's when the selector has no destination, and
  preserves all sixteen address bytes for IPv6, including mapped IPv6
  prefixes. Policies and a state's legacy selector use the same writer,
  so a transport selector can match its canonical state-scope record exactly.
  Patch: `netlink-xfrm-10-selector-prefix-family.patch`.
- The policy reader preserves source and destination port masks, including partial
  masks and an exact port zero. The writer sends a non-zero mask as given and
  derives the mask from the port value only when the mask is zero, so Ze can
  install an exact ICMP type or code of 0 and a mask-aligned ICMP code block
  (RFC 4301 Section 4.4.1.1, `xfrmSelectorPort`).
  Patch: `netlink-xfrm-06-selector-port-masks.patch`.
- The policy reader decodes selectors using each message's selector family.
  An all-family dump keeps `0.0.0.0/0` and `::/0` distinct, and IPv6 prefixes
  whose trailing bytes are zero retain their IPv6 identity. Tunnel endpoints use
  their template's family, which can differ from the selector family.
  Patch: `netlink-xfrm-04-readback-message-family.patch`.
- The state reader uses the SAD message family for both outer addresses and the
  nested selector's family for its prefixes. The same address conversion serves
  the policy reader, so `2001:db8::` remains distinct from `32.1.13.184` even when
  SPI, protocol and interface id agree. Patch: `netlink-xfrm-04-readback-message-family.patch`.
  Nested selectors retain raw port masks. Patch: `netlink-xfrm-06-selector-port-masks.patch`.
- `XfrmState` gains `AFUnspec`. The state writer sets `XFRM_STATE_AF_UNSPEC` in
  `xfrm_usersa_info.flags` when it is true, and the state reader reports the flag.
  Upstream sets no flag but `XFRM_STATE_ESN`, so a tunnel-mode state with no
  selector could not be stored as serving both inner families (see "A tunnel-mode
  state with no selector carries `XFRM_STATE_AF_UNSPEC`" above).
  Patch: `netlink-xfrm-07-state-af-unspec.patch`.
- `XfrmState` gains `NoPMTUDisc`. The state writer sets `XFRM_STATE_NOPMTUDISC`
  when it is true, and the state reader reports the flag. It is the only way to
  ask the kernel for a clear DF bit in the tunnel header (see "The outer header
  DF bit" below).
  Patch: `netlink-xfrm-08-state-no-pmtu-disc.patch`.
- `XfrmState` gains `ICMP` and `XfrmPolicy` gains `ICMP`. The writers set
  `XFRM_STATE_ICMP` and `XFRM_POLICY_ICMP` when they are true, and the readers
  report them (see "ICMP error messages carried by a Child SA" below).
  Patch: `netlink-xfrm-09-icmp-flag.patch`.
- `xfrmStateApplyESN` permits `ESN: true` with `ReplayWindow == 0` when
  `SADir == XFRM_SA_DIR_OUT`, matching Linux 6.10+ outbound direction rules. It
  sets `XFRM_STATE_ESN`, clears `msg.ReplayWindow`, and appends the 24-byte
  `XFRMA_REPLAY_ESN_VAL` attribute through `writeReplayEsn(0)`. Inbound and
  directionless states still refuse `ReplayWindow == 0` with ESN enabled.
  Patch: `netlink-xfrm-11-state-esn-outbound-zero-window.patch`.
- `XfrmState` gains `ExtraAttrs`, a list of `XfrmAttr` values (an attribute
  type and its raw value) for attributes the library does not model. The state
  writer sends each one unchanged directly after `xfrm_usersa_info`, and the
  state reader returns each attribute whose type is above `XFRMA_MAX`, with its
  own copy of the value. Ze carries `XFRMA_STATE_SCOPE` through it. The hook
  names no Ze concept: the scope's wire form and the GETDEFAULT capability
  receipt live in Ze's dataplane (see "Carried kernel scope ABI"
  above). No upstream pull request is opened for it.
  Patch: `netlink-xfrm-90-state-extra-attributes.patch`.
<!-- source: internal/le/vendorpatch/patches/ -- netlink-xfrm-*.patch, XFRM state and policy decoding corrections -->

`TestXFRMReadbackPolicyTunnelAddressFamily` installs an IPv4 policy with IPv6
tunnel endpoints whose trailing bytes are zero, including `2001:db8::`.
It checks both endpoints through the backend and checks that removal clears the
policy from the kernel dump.
<!-- source: internal/component/ike/dataplane/xfrm_readback_integration_linux_test.go -- TestXFRMReadbackPolicyTunnelAddressFamily -->

Keep the patches and their drift test outside `vendor/` because `go mod vendor`
replaces that directory. After every vendor refresh, run this command from the
repository root. It vendors the modules again and applies every patch under
`internal/le/vendorpatch/patches/` in file-name order:

```sh
./le setup install
```

`TestNetlinkXFRMPatchApplied` uses `git apply --reverse --check` to require the
exact corrections with their context lines, in a subtest named after each file
of the XFRM series under `internal/le/vendorpatch/patches/`. It lives in
`internal/le/vendorpatch`; run it alone with
`go test ./internal/le/vendorpatch -run TestNetlinkXFRMPatchApplied`.

## The outer header DF bit

RFC 4301 Section 8.1: "This means that it MUST be possible to configure the
implementation's treatment of the DF bit (set, clear, copy from inner header)
for each SA.  This applies to SAs where both inner and outer headers are IPv4."
The peer's `df-bit` leaf (`ipsec.SiteToSitePeer.DFBit`) is that setting. The
engine copies it onto the Child SA (`ChildSA.DFBit`, inherited by a rekey) and
`installChildDataplane` sets `SAParams.DF` on the outbound tunnel-mode state
only: the inbound state decapsulates and emits no header, and a transport-mode
SA builds none.

`dataplane.DFTreatment` has three values, and its zero is `DFCopy`, the option
Section 8.1 makes mandatory and the kernel's default. A caller that states
nothing, the RFC 4552 OSPFv3 installer included, builds the state it built
before. `outerHeaderTreatmentError` refuses a treatment other than copy on a
transport-mode SA, an inbound SA or an SA whose outer header is IPv6, on every
backend.

| Treatment | Linux XFRM (`xfrmNoPMTUDisc`) | VPP (`vppTunnelFlags`) |
|-----------|-------------------------------|-------------------------|
| copy | no flag: `xfrm4_tunnel_encap_add` copies `XFRM_MODE_SKB_CB(skb)->frag_off & htons(IP_DF)` | `ENCAP_COPY_DF`, read by `tunnel_encap_fixup_4o4_w_chksum` |
| clear | `XFRM_STATE_NOPMTUDISC`: the same expression writes 0 | no flag: `tunnel_build_v4_hdr` never writes DF |
| set | refused: no XFRM flag or attribute sets it (`XFRMA_IPTFS_DONT_FRAG` is IP-TFS only) | refused: `ENCAP_SET_DF` is read by the ipip plugin alone, never by `esp_encrypt` |

Before this, no VPP SA carried `ENCAP_COPY_DF`, so every VPP tunnel cleared
DF. The zero value now copies on both backends.

Commit refuses `df-bit set` and a non-copy treatment on a transport-mode or
IPv6-addressed peer (`ValidateOuterHeader`, `internal/component/ike/ipsec/outer_header.go`),
so the backend refusals are defence in depth. Setting DF on Linux needs a
mechanism the stock kernel lacks. The owner chose a Ze kernel patch after the
first release over rewriting the ESP packet after the transform
(`plan/post-release/kernel/spec-xfrm-outer-df-set-dscp.md`); until it lands, the
refusal stands.
<!-- source: internal/component/ike/dataplane/outer_header.go -- DFTreatment, outerHeaderTreatmentError -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmNoPMTUDisc -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppTunnelFlags -->
<!-- source: internal/component/ike/engine/child.go -- installChildDataplane -->

### The outer header DSCP

RFC 4301 Section 5.1.2.1 note 5: "If the packet will immediately enter a domain
for which the DSCP value in the outer header is not appropriate, that value MUST
be mapped to an appropriate value for the domain". The peer's `dscp-map` leaf
(`SiteToSitePeer.OuterDSCP`) reaches `SAParams.OuterDSCP` on the outbound
tunnel-mode state the same way as `df-bit`. `dataplane.OuterDSCP` is copy (zero)
or `0x80 | dscp` built by `FixedOuterDSCP`.

| Treatment | Linux XFRM (`xfrmDontEncapDSCP`) | VPP (`vppTunnelFlags`, `vppTunnelDSCP`) |
|-----------|----------------------------------|------------------------------------------|
| copy | no flag: `xfrm4_tunnel_encap_add` writes `XFRM_MODE_SKB_CB(skb)->tos` | `ENCAP_COPY_DSCP` |
| 0 | `XFRM_SA_XFLAG_DONT_ENCAP_DSCP`: the outer DS field is written 0, ECN still encapsulated | `Dscp` 0, no copy flag |
| 1 to 63 | refused: no flag or attribute writes another value | `Dscp` set: `tunnel_build_v4_hdr` writes `t_dscp << 2` |

Before this, no VPP SA carried `ENCAP_COPY_DSCP`, so every VPP tunnel wrote
DSCP 0 into its outer header, against the table's "copied from inner hdr".
<!-- source: internal/component/ike/dataplane/outer_header.go -- OuterDSCP, outerDSCPError -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmDontEncapDSCP -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppTunnelFlags, vppTunnelDSCP -->

## ICMP error messages carried by a Child SA

RFC 4301 Section 6.2 asks two things of an ICMP error carried by an SA: an
inbound one whose own headers miss the SA's selectors is checked against the
header it embeds, reversed, and dropped if that header does not match; an
outbound one no SA or SPD entry carries goes through the SA of the return
traffic of the packet it reports. The peer leaf `icmp-error-check` (default
true, `ipsec.SiteToSitePeer.SkipICMPErrorCheck`) turns both on. The engine sets
`SAParams.ICMPErrorCheck` on the inbound state and `SPParams.ICMPErrorReturn` on
each outbound policy (`installChildSA`, `childPairPolicy`).

The Linux backend lowers them to `XFRM_STATE_ICMP` and `XFRM_POLICY_ICMP`.
With the state flag, `icmp_rcv` and `icmpv6_rcv` answer a failed inbound policy
check by checking again on the reversed embedded header, which then meets the
Child SA's inbound protect entry or the discard catch-all. With the policy
flag, `icmp_route_lookup` and `icmpv6_route_lookup` may send an error the node
generates through the outbound policy its reversed header matches; without it
`xfrm_lookup_with_ifid` answers `-ENOENT` to that lookup. Linux refuses the
state flag on an SA flagged outbound, and the backend refuses either flag where
the kernel never reads it.

A forwarded ICMP error arriving on a Child SA reaches Linux's
`xfrm_in_fwd_icmp` only when no ordinary FWD policy matches its own headers.
The XFRM backend therefore uses the namespace's FWD default disposition for
`unmatched`, leaving explicit catch-alls in IN and OUT. An XFRM interface has
no explicit FWD catch-all either; its Child SA's FWD PROTECT entries remain.
The payload lookup runs before the namespace default, so a consistent quoted
header can find its Child policy while an unmatched one is refused. A
tunnel-mode secpath without a matching policy is refused even when the
namespace default accepts. The inbound state selector and `icmp-error-check`
still decide whether the error may pass the earlier per-SA selector check.

`ForwardDefaultInstaller` is an optional backend strategy. XFRM reads the
namespace defaults, snapshots FWD once, writes only FWD through
`XFRM_MSG_SETDEFAULT`, and reads it back. IN and OUT defaults stay unchanged.
A failed final-entry install rolls FWD back to the preceding apply. Release
restores the original FWD value only after the SPD ledger and remaining final
entries are clear; a failed removal keeps the lease. Reload, rollback and
release refuse an observed change by another policy manager. Linux has no
compare-and-swap operation for this value, so other policy managers must
serialize their writes with Ze. Other backends keep their existing final-entry
strategy.

Beside the rules of an earlier engine, the value that Ze finds is that of the engine and not
of the host. So three ends treat it in three ways:

| The end | The forwarding default |
|---------|------------------------|
| The rules stay | Stays as it is |
| All rules go, and this engine found old rules | Becomes `accept`, the value of a host without IPsec |
| The engine was never in service, and the old rules stay | Becomes again what this engine found |

While the takeover waits Ze does not change it, because nobody knows yet whose value it is.

The runtime check `ipsec-forward-default`, under
`doctor-ipsec-forward-default`, reads the same native defaults and held claim
without changing either. It reports an unreadable host, an observed change by
another policy manager, and an incomplete restoration even when the current
value still equals Ze's last write. Public backend refusals carry the problem,
consequence and next command as an operator error. A final-removal failure is
also raised once per removal pass through SDK `RaiseIssue`; both process modes
use that transport. The engine releases its dataplane before explicitly closing
the SDK. A daemon disconnect may already have closed the connection, so a failed
report attempt retains a coded error line with its own log command. The log line,
the report-bus event and the doctor finding all carry the failure as an error:
the namespace then holds a forwarding disposition Ze did not decide.

A forwarded error leaving towards a Child SA is mapped to the return SA by
`xfrm_out_fwd_icmp`, which `__xfrm_route_forward` calls. Stock Linux calls it
only after the out lookup passed the error untransformed
(`if (dst && !dst->xfrm)`), so an out BLOCK, the catch-all under `unmatched
discard` or an operator `out` or `both` discard, answers `-EPERM` first and the
error is dropped before the mapping is tried.

**Owner decision, 2026-11-20: the forwarded mapping is Ze's kernel's.** K1
(`deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch`) extends
`__xfrm_route_forward`: its out lookup keeps the route's reference on an error
(`XFRM_LOOKUP_KEEP_DST_REF`), and when that lookup answers `-EPERM` the error
tries `xfrm_out_fwd_icmp` (`xfrm_out_fwd_icmp_block`), as `icmp_route_lookup`
already continues on `-EPERM` for an error this host generates. So a mappable
forwarded error is mapped into the return SA when an operator `out` or `both`
discard covers it, and under the catch-all discard. The mapping keeps its own
limits:

- only the types `icmp_err_packet` maps: under K1 every IPv4 error type
  `icmp_is_err` names (3, 4, 5, 11 and 12) and every ICMPv6 type below 128;
- only a return policy that carries `XFRM_POLICY_ICMP`, which the
  `XFRM_LOOKUP_ICMP` lookup requires (`ICMPErrorReturn`, set for a peer with
  `icmp-error-check true`);
- only an answer that is an XFRM bundle: an error the mapping cannot carry, a
  non-error message such as an echo request included, stays dropped as the
  BLOCK said, and never leaves in clear.

`ip6_forward` reaches the same function through `xfrm6_route_forward`, so a
forwarded ICMPv6 error takes the same path. The kernel advertises the path as
K1 feature bit 6 (`XFRM_ZE_CAP_ICMP_FORWARD_MAP`), and Ze requires it as it
requires bit 5 (`checkXFRMStateScopeCapabilities`): a kernel without it installs
no Child SA. The stock-kernel route Ze carried before the ruling (out ALLOW
entries above the catch-all and an nftables drop table, `516671704b`) is removed, not
kept beside it, so Ze installs nothing of its own for this mapping. An out lookup
that answers untransformed is unchanged: a bypass that covers the error, an
operator's or the out transit gate of an `in` or `both` ICMP bypass
(`spdTransitPolicies`), carries an error the mapping cannot carry in clear, as
the bypass says. The VPP backend reads no ICMP payload on either path and
refuses both requests (`vppUnsupportedSA`, `vppICMPErrorReturnError`).
<!-- source: deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch -- xfrm_out_fwd_icmp_block, __xfrm_route_forward, XFRM_ZE_CAP_ICMP_FORWARD_MAP -->
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_linux.go -- checkXFRMStateScopeCapabilities -->

The outbound flag overrides an operator SPD entry, so config verify refuses the
pair rather than install an entry the kernel does not honour
(`verifyICMPOverlap`, `icmp_overlap.go`, the last step of
`validateIPsecSections`, the offline verifier that `ze config validate`, every
commit door and `OnConfigVerify` run). `icmp_route_lookup` maps an error whose
normal lookup answered the plain route, and a template-free allow policy (a
BYPASS entry) answers that route as no policy does, so `refuseICMPErrorBypass`
refuses a peer with the check on beside `unmatched bypass`, or beside a bypass
entry that is protocol 0 or the family's ICMP protocol, ICMP type any or an
error type the kernel sends (`icmpErrorTypesV4`, `icmpErrorTypesV6`, which name
their kernel callers), and one of whose OUT allows sends to the peer's remote
selectors (`icmpErrorSides`): the out half of an out or both entry, whose
destination is the entry's remote prefix, and the OUT transit gate of an in or
both entry ("Transit traffic" below), whose destination is the entry's local
prefix. The gate is a template-free allow like the out half, so an error this
node sends to the entry's local prefix meets it in the first lookup and is
mapped the same way. K1 bit 7 does not change that: the OUT gate carries no
`XFRM_POLICY_ICMP`, and the first lookup reads no flag. It is conservative: it
does not narrow on the side of the entry that names the error's source, or on
its order, because the Ze address of the ICMP message is unknown at commit. An
entry below the peer's protect policy is overridden for every triggering packet
whose Ze address is outside the local selectors; a protocol-0 bypass above it
may not be overridden for every triggering packet, but it is for some.

**Owner decision, 2026-11-19: the kernel honours an operator discard.** The
inbound flag no longer overrides one. K1 runs the reverse check for ICMP error
types alone and stops it at an inbound BLOCK policy the message matches as
received, unless the policy carries `XFRM_POLICY_ICMP`, which only the
catch-all's inbound discard does (the state-scope section above). So no commit
refuses an `in` or `both` discard entry beside a peer with the default
`icmp-error-check`: the entry drops the traffic it names, ICMP included, and
nothing tells the operator to turn the Section 6.2 check off to get a working
discard. Ze requires that kernel behaviour through capability bit 5
(`checkXFRMStateScopeCapabilities`).

A `vti bind` peer is skipped by refusal A. Its policies carry the xfrm
interface's if_id, and an operator entry if_id 0. The reverse lookup of
`icmp_route_lookup` and `icmpv6_route_lookup` is `xfrm_lookup`, which is
`xfrm_lookup_with_ifid` with if_id 0, and `xfrm_policy_match` refuses a policy
whose if_id differs, so that peer's out policy is never the mapping target.
ICMP decrypted on the interface is policy-checked at its if_id
(`xfrmi_decode_session`), where no operator entry is consulted, and where the
interface catch-all's inbound discard carries `XFRM_POLICY_ICMP` too.

The start is never verified, so `warnICMPOverlapAtStart` logs the same refusal
at Error level under `config-plugin-verify`, the code under which the
`config-semantics` doctor check reports it: that check runs every plugin's
offline verifier over the running configuration, so the IPsec plugin carries
no doctor check of its own for it.

**Owner decision, 2026-11-19: start-up never refuses the IPsec block.** A boot
configuration that holds a conflict a commit would refuse is kept, and so is an
SPD entry that fails to install at boot: Ze installs what it can, logs each
problem at Error, and `ze doctor` reports the conflict and the command that
fixes it. The door's trap records why: an earlier start-time refusal left a box
with no tunnels at all. The one exception is a data-plane mismatch (for example,
`vpn ipsec` under `interface backend vpp`): the data-plane compatibility verdict
in `LoadConfig` refuses daemon start with the same refusal commit, reload, and
`ze config validate` give.

<!-- source: internal/component/ike/engine/icmp_overlap.go -- refuseICMPErrorBypass, verifyICMPOverlap, warnICMPOverlapAtStart -->
<!-- source: internal/component/ike/engine/config.go -- validateIPsecSections -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmStateFromParams, xfrmPolicyFromParams -->
<!-- source: internal/component/ike/engine/child.go -- childPairPolicy -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppICMPErrorReturnError -->
<!-- source: internal/component/ike/dataplane/xfrm_forward_default_linux.go -- ApplyForwardDefault, ReleaseForwardDefault, changeForwardDefault -->
<!-- source: internal/component/ike/engine/unmatched.go -- installUnmatched, removeUnmatched, forwardDefaultInstaller -->
<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- interfaceForwardDefault -->
<!-- source: internal/component/ike/engine/doctor_forward_default_linux.go -- answerForwardDefault -->
<!-- source: internal/component/ike/engine/register_forward_default_linux.go -- init -->
<!-- source: internal/component/ike/engine/register_forward_default.go -- raiseForwardDefaultRefusal, logForwardDefaultRefusal -->

## Path MTU of a Child SA

RFC 4301 Section 8.2.1 maps a PMTU message to its SA and updates "the SAD PMTU
field, taking into account the size of the AH or ESP header that will be
applied, any crypto synchronization data, and the overhead imposed by an
additional IP header, in the case of a tunnel mode SA." Ze holds no PMTU field
of its own: Linux keeps it on the SA's outer route and derives the inner one
per packet.

| Step | Linux function |
|------|----------------|
| Map an ICMP Fragmentation Needed or Packet Too Big about an ESP packet to the SA by SPI, and lower the outer route's PMTU | `esp4_err`, `esp6_err`, `xfrmi4_err`, `xfrmi6_err`, then `ipv4_update_pmtu` / `ip6_update_pmtu` |
| Derive the inner MTU: outer PMTU less header_len (ESP header, IV, outer IP header), ICV, block alignment and the 2-octet trailer | `xfrm_bundle_ok`, `xfrm_state_mtu` |
| Case 1 and 3: discard and send a PMTU ICMP carrying the inner MTU | `xfrmi_xmit2` (route-based), `ip_forward` / `ip6_forward` against the bundle MTU (policy-based), `xfrm4_tunnel_check_size` / `xfrm6_tunnel_check_size` for local traffic |
| Case 2: DF clear, encrypt, then fragment the ESP packet | `ip_finish_output` on the outer route |
| Section 8.2.2 aging: the exception expires after `mtu_expires` and the route's MTU is the device MTU again | `__ip_rt_update_pmtu`, `ipv4_mtu`; `rt6_do_update_pmtu`, `rt6_check_expired` |

The state Ze installs decides two inputs: the overhead (`xfrmStateFromParams`
writes the ESP transform and ICV length) and whether a PMTU is learned at all
(`xfrmNoPMTUDisc`: with `df-bit clear` an IPv4 tunnel header carries no DF, so
routers fragment it and return nothing). The aging period is
`net.ipv4.route.mtu_expires` and `net.ipv6.route.mtu_expires`, registered as
known keys with the range 1 to 2147483 in `internal/core/sysctl/known_linux.go`
and set through `sysctl { setting ... }`.

`rfc4301_pmtu_integration_linux_test.go` proves the three cases, the overhead
and the IPv4 aging between namespaces, for a route-based and a policy-based
SA and for both outer families. The IPv6 sysctl table is not exported to a
network namespace another user namespace owns (`ipv6_route_sysctl_table_size`),
so the IPv6 aging leg is `rfc4301_pmtu_ipv6_integration_linux_test.go`, tagged
`integration`, which runs as root in the QEMU guest.

VPP has no equivalent. `esp_encrypt.c` holds no path MTU, `icmp4.c` acts on no
Fragmentation Needed, and `ip_path_mtu.c` is a configured per-destination value
with no learning and no aging, so over VPP the SA's PMTU is the egress
interface MTU.
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmNoPMTUDisc, xfrmStateFromParams -->
<!-- source: internal/core/sysctl/known_linux.go -- init -->

## Traps this code exists to avoid

**A nil dataplane looks like working code.** `Get()` returns nil when `Load()`
was never called, and `createFirstChildSA` then skips installation in silence.
Tests passed and the kernel held zero SAs. `Load(ikeDataplaneNameFor(cfg))` in
`ensureInitialized` (run by `runEngine`'s `OnConfigure` and `OnConfigApply`) is
what closes it. A new call path that installs SAs must not reintroduce the
silent skip.

**A hardcoded interface id only works by accident.** `resolveIfID` was 1, which
worked only if an XFRM interface happened to carry that id. It then read a config
field nothing assigned, so every bound peer installed unbound. It now resolves the
bound interface's if_id, 0 means no binding, and a dangling binding is an error.

**Dead peer detection needs its last-sent time initialized.** A zero value fires
a probe immediately on creation.

**Stopping a session can outrun child creation.** `reconcilePeers` calls `Stop`,
which triggers the child cleanup inside `maintainSA`, but the child may not
exist yet if the session is still in IKE_SA_INIT. The explicit child removal
after `Stop` in reconcile covers that race.

**A new peer field needs no edit to the comparison.** `peerConfigChanged`
decides whether to restart a session, and it asks one question:
`ipsec.SiteToSitePeer.Equal`, which compares the whole peer value. A member
added to the struct is compared on the day it is added, so a config change to it
restarts the session and reaches the wire. Subtracting a member from that
comparison is allowed, and it has to be done by name with the reason recorded on
`Equal`. It used to be the other way round: two hand-written field lists, one
here and one in `Changed`, that did not even name the same eight members, and a
member left out of both was ignored in silence.

<!-- source: internal/component/ike/engine/reconcile.go -- reconcilePeers, peerConfigChanged, Stop -->
<!-- source: internal/component/ike/ipsec/types.go -- SiteToSitePeer.Equal -->

**One field cannot carry both the KEYMAT role and the selector orientation.**
`ChildSA.Selectors` is stored in TSi/TSr order. `ChildSA.SelectorsLocalIsTSi`
says which half of each pair is this node's side, and the policy install reads
it. `ChildSA.LocalIsInitiator` answers a different question: which KEYMAT half
keys this pair (RFC 7296 Section 2.17). The two agree for a set the exchange in
hand negotiated, and they part company for a set the replacement inherited, so
one field cannot serve both.

Reading it to orient those selectors installed a port-swapped policy at the first
peer-initiated rekey. The kernel then protected the peer's port as this node's.
`samePolicySelector`, which the removal asked then, stopped recognizing the pair the replacement shares its
policy with, so retiring the superseded pair removed the live pair's policy.

The orientation travels with the selectors it describes, so it names the exchange
that NEGOTIATED them. `newRekeyedChild` takes the set this rekey agreed, which
both roles hand it as `sa.NegotiatedPairs`, and stores it with that exchange's
orientation: the end that sent Ni is TSi (RFC 7296 Section 2.9). A rekey that
negotiates no set at all keeps the retired pair's selectors AND its orientation,
so the next rekey still has an RFC 7296 Section 2.9.2 floor. The KEYMAT role is
read for neither case.

<!-- source: internal/component/ike/engine/child.go -- ChildSA.SelectorsLocalIsTSi, selectorPort -->
<!-- source: internal/component/ike/engine/rekey.go -- newRekeyedChild -->

**Key material flows through four hops and each one must clear.** Derivation,
the child key struct, the SA parameters, then the install call. Any new path
inherits the clear chain.

<!-- source: internal/component/ike/crypto/keys.go -- DeriveChildSAKeys, ChildSAKeys.Clear -->
<!-- source: internal/component/ike/engine/child.go -- ChildSA.Clear -->

## SPD dispositions

RFC 4301 Section 4.4.1 gives the Security Policy Database three dispositions,
and `SPAction` carries all three. `SPActionProtect` is 0 on purpose, so a caller
who forgets the field gets a policy that protects rather than one that passes
traffic in the clear.

| Disposition | Producer | Linux XFRM | VPP |
|---|---|---|---|
| PROTECT | `childPolicies`, from a negotiated Child SA | `allow` with a template | `IPSEC_API_SPD_ACTION_PROTECT` |
| BYPASS | the operator `vpn ipsec policy` list, `unmatchedPolicies` under `vpn ipsec unmatched bypass`, `xfrmInterfaceExemptions` for every bound XFRM interface, and the delivery and outbound forward entries of a Child SA | `allow` with no template. The outbound forward entry has an optional one | `IPSEC_API_SPD_ACTION_BYPASS` |
| DISCARD | the operator `vpn ipsec policy` list, `unmatchedPolicies` under `vpn ipsec unmatched discard`, `interfaceSPDCatchAll` for every bound XFRM interface under either value, and `tunnelHolds` for every tunnel that names its networks | `block` | `IPSEC_API_SPD_ACTION_DISCARD` |

The template-free XFRM action mapper is called only after `isTemplateFree`
selects BYPASS or DISCARD. An unnamed action at that internal mapper raises a
`BUG` panic; an explicit PROTECT input still returns its existing unsupported
operation error because it belongs to the template path.
The VPP mapper receives actions from the same local policy builders or checked
operator policy parsing. It also asserts `BUG` for an unnamed internal action
rather than choosing a VPP disposition.

On VPP, Ze binds its one SPD to the WAN interface named by `vpn ipsec interface`
(`BindPolicyInterface`, `vppPolicyInterface`). It installs explicit IKE UDP 500
and 4500 BYPASS entries (`ensureIKEBypass`) and the final entry of each family and
direction before it binds the interface. An SPD without them passes an inbound packet
that matches nothing. So each path that binds fills the SPD first: a start, a commit, a
move to another interface, a late interface and the replay after a restart of VPP. A
policy that would bind with no final entry known is refused (`ensureSPD`). A commit
whose final entry VPP refuses binds nothing. A start binds with the entries that VPP
took, so that tunnels come up, and the timer tries the others again. An undo unbinds
before it takes a final entry away, and keeps them all when VPP refuses the unbind
(`undoSPDInstall`).
VPP answers a dump with its own guess of each address family, so Ze compares an entry in
the form of the dump (`vppSPDEntryMatchesDump`). Otherwise `::/0` looks absent and goes
in again with each commit. Each
outbound tunnel `PROTECT` entry also installs one refcounted, outbound-only
`(local/32 -> remote/32, proto=ESP/AH)` BYPASS entry (`ensureTunnelEncapBypass`,
`PolicyRoleTunnelEncapBypass`). Outer packets from `esp4/6-encrypt` then pass
`ipsec4/6-output-feature`, while inbound AC-10 filtering stays strict. Every
Child SA policy, operator `vpn ipsec policy` entry, and `PolicyRoleCatchAll`
final entry carries `SPParams.IfIndex` 0 and lands in that bound WAN SPD, while
non-zero kernel indexes (OSPF RFC 4552, `xfrmInterfaceExemptions`) stay refused
with `dataplane.ErrNotSupported`.

VPP declares `CatchAllSupported() == nil` and `CatchAllUnavailable: false` and
omits `SADirFwd` (`!RequiresForwardPolicy()`, checked by `omitsCatchAllForward`),
so `installUnmatched` and `removeUnmatchedWithAction` program and clean up `IN`
and `OUT` `PolicyRoleCatchAll` entries for IPv4 and IPv6 on the bound WAN SPD.
`vppPriority` maps `PriorityUnmatched` (`p > math.MaxInt32`) to `math.MinInt32`
(`-2147483648`), strictly below the maximum operator `order 2147483647`
(`-2147483647`), and `policyInfoFromVPP` reads `math.MinInt32` back as
`PriorityUnmatched`. Template-free entries (`BYPASS`/`DISCARD`) upsert and match
by selector (`vppSameSPDSelector`) in `recordedEntry` so changing or tearing
down a `PolicyRoleCatchAll` entry succeeds cleanly even if the removal probe
carries a different disposition. On an empty `vpn ipsec {}` block under
`RequiresPolicyInterface()`, `applyConfigLocked` skips catch-all installation
and `clearPolicyInterface` removes the running one, after the operator entries, at the end of the commit; when a deferred WAN interface
binds at runtime, `retryPolicyInterface` re-runs `assertUnmatched` before
`retryRefusedSPDPolicies` so the final entry sits in force ahead of deferred
operator rules. No refusal of an operator entry is dropped, on VPP or on XFRM:
constrained non-TCP/UDP/SCTP selectors (`ErrSAOptionRefused`), unbound or
conflicting WAN interfaces (`ErrPolicyInterfaceUnresolvable`,
`ErrPolicyInterfaceSPDConflict`), VPP API errors, and `ErrNotSupported` all
fail reload (`reconcileSPDPolicies`) and follow the install-log-doctor
start-up rule (`installSPDPoliciesAtStart`).
VPP patch `0109`
(`third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch`,
`third_party/vpp-patches-v26.06/README.md`) enforces inbound BYPASS and DISCARD
L4 matching, RFC 3948 UDP 4500 classification, priority ties, and hash-table
exclusion. `TestVPPRealCleartextProbe` and `TestVPPRealCleartextCatchAllProbe`
prove patch `0109` and live `PolicyRoleCatchAll` `DISCARD`/`BYPASS`/removal
end-to-end. VPP patch `0110`
(`third_party/vpp-patches-v26.06/0110-tunnel-fix-encap-copy-df-ip4-checksum.patch`)
fixes outer IPv4 checksum updates under `ENCAP_COPY_DF` (RFC 4301 Section 8.1
`df-bit copy`). The `ipsec-vpp-tunnel` scenario proves it end to end
(`docs/architecture/testing/interop.md`).
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppPolicyInterface, SetPolicyInterface, ensureIKEBypass, ensureTunnelEncapBypass, vppBackend.CatchAllSupported, vppPriority, vppBackend.recordedEntry, vppSameSPDSelector -->
<!-- source: internal/component/ike/dataplane/vpp_readback.go -- vppBackend.policyInfoFromVPP -->
<!-- source: internal/component/ike/engine/unmatched.go -- omitsCatchAllForward, removeUnmatchedWithAction -->
<!-- source: internal/component/ike/engine/apply.go -- ikeEngineState.applyConfigLocked, ikeEngineState.teardownEmptyPolicyInterfaceCatchAll, ikeEngineState.retryPolicyInterface -->
<!-- source: internal/component/ike/engine/spd_policy.go -- reconcileSPDPolicies, installSPDPoliciesAtStart -->
<!-- source: internal/component/ike/engine/child.go -- isXFRMUnsupported -->
<!-- test: internal/component/ike/dataplane/rfc4301_final_entry_vpp_test.go TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf, TestRFC4301VPPFinalSPDEntryRefusesInvalidDisposition -->
<!-- test: internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go TestVPPRealCleartextProbe, TestVPPRealCleartextCatchAllProbe -->
<!-- test: internal/component/ike/engine/vpp_unmatched_test.go TestVPPUnmatchedDiscardAcceptedAtVerifyAndApplied, TestVPPFinalEntryInstalledFirstRemovedLastAndEmptyConfigCleanup -->

**VPP recovery on `vpp/reconnected` and `vpp/adopted`.** Because the IKE engine
drives `vppBackend` incrementally through `SetPolicyInterface`, `InstallSA`,
`RemoveSA`, `InstallPolicy`, and `RemovePolicyParams`, `vppBackend` retains the
operator's desired VPP state under `b.mu`: `desiredPolicyIface`, ordered
`desiredSAs` keyed by `saIdentity`, and ordered `desiredPolicies` (kept in sync
with `forgetSPDEntry` across removals, supersedes, and `RemoveSA` cleanup).
When `runEngine` loads or switches the dataplane at runtime (never during Stage
1 declaration), it calls `dataplane.AttachEventBus`, which invokes
`EventBusAttacher.AttachEventBus` on `vppBackend` to start one coalesced
`iface.FollowDataplaneRestored` worker stopped cleanly outside `b.mu` in
`vppBackend.Close`:

- **Form (2) restart (`vpp/reconnected`):** runs after `iface` recreates VPP
  interfaces and LCP pairs. Gated by `incarnation.Tracker` and the recorded GoVPP
  connection generation (so an unrelated `iface` commit on the same healthy VPP
  process does not wipe live state when a working channel is held),
  `onDataplaneRestored` closes the old channel, opens a fresh channel, clears all
  VPP-side handle maps (`sadIDs`, `nextSadID`, `spdID`, `spdBound`,
  `spdEntries`, `policySwIfIndex`, `wanIKEAddrs`, `ikeBypass`, `protectLocal`,
  `encapBypass`, `protectEncap`, `spdOrigin`, `spdMeta`), and looks for Ze's SPD in VPP
  (`findOldRulesLocked`). A new VPP has none, and the replay makes a new one. A VPP that was
  only out of reach still has it, and the replay goes into that SPD, which stays bound. In
  both cases it puts in the IKE bypasses, `desiredSAs` in installation order, the final entries, the other
  `desiredPolicies` in installation order, and the bind of `desiredPolicyIface` last, where
  VPP does not judge that interface yet (`reconcileDesiredStateLocked`). What the SPD held
  before goes once all of it is in (`settleAfterReplayLocked`). When Ze lost VPP before its own
  takeover was settled (`ownSPD`), the replay removes nothing: the SPD still holds the tunnels
  of an earlier ze, and the takeover starts again with the holds. When VPP refuses a final entry, the bind still
  follows. The engine learns it after `b.mu` is released
  (`RegisterVPPRecoveryCatchAllSink`), reports `doctor-ipsec-spd-catch-all-missing`, and
  its timer tries again.
- **Form (1) adoption (`vpp/adopted`):** when `incarnation.Tracker.Same` proves
  the same VPP process, `reconcileAdoptedLocked` opens a fresh channel on the
  active connector to replace the fenced channel and idempotently reconciles
  `desiredPolicyIface`, `desiredSAs` (updating existing `sadID`s in place), and
  `desiredPolicies` (`spdEntryPresent` avoids duplicating entries the adopted
  VPP process still holds while restoring any missing entry).
<!-- source: internal/component/ike/dataplane/dataplane.go -- EventBusAttacher, AttachEventBus -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppBackend.Close, vppBackend.InstallSA, vppBackend.RemoveSA -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppBackend.SetPolicyInterface, vppBackend.InstallPolicy -->
<!-- source: internal/component/ike/dataplane/vpp_restored.go -- vppBackend.AttachEventBus, vppBackend.onDataplaneRestored, vppBackend.reconcileAdoptedLocked, vppBackend.reconcileDesiredStateLocked -->
<!-- source: internal/component/ike/engine/register.go -- runEngine -->
<!-- test: internal/component/ike/dataplane/vpp_restored_test.go TestVPPBackendReplaysDesiredStateOnReconnected, TestVPPBackendReconcilesIdempotentlyOnAdopted, TestVPPBackendCloseStopsRecoveryWorkersCleanly, TestVPPBackendDesiredStateSurvivesFailedReapply -->

**Flat XFRM pair projection for operator SPD entries (`MaxSPDPolicyPairs = 256`).**
An operator `vpn ipsec policy` entry accepts `policy:address-member` on both
`local prefix` and `remote prefix`. As recorded in `## Facts` (2026-12-14),
chained nftables set lookups with `XFRMA_MARK` failed exact equivalence on
Linux `7.3.0-ze` on three independent kernel behaviors (IPv6 local OUT hitting
`BLOCK` before `NF_INET_LOCAL_OUT`, IPv4 local OUT marked `DISCARD` failing to
drop under `unmatched allow`, and `policyroute` full-32-bit `meta mark set`
clobbering the mark on IN and FWD/OUT). Ze therefore projects each operator SPD
entry into flat XFRM policies for every distinct same-family `(local, remote)`
pair (IPv4 pairs, then IPv6 pairs).

`MaxSPDPolicyPairs` (256 pairs per entry, up to 1,024 kernel policies across
OUT, IN, FWD, and gate) lives in `internal/component/ike/ipsec/policy_group.go`
independently of `MaxPeerTrafficSelectorPairs` (64). `parseSPDPolicy`
checks the pair budget by division before multiplication across families so an
oversized cross product is refused before allocation, and checks represented
family compatibility (`resolutionRepresentedFamilies`) ahead of
`EmptyComplements` inertness so disjoint nonempty families always fail. When
either side is explicit nobody (`resolutionIsNobody`) or a family-compatible
empty complement leaves zero pairs, `SPDPolicy.Inert` is set and
`EffectivePairs` returns nil, withdrawing all prior kernel projections on
reload. `spdEntryPolicies` projects every pair in `EffectivePairs` through the
existing direction, ICMP mask, and transit rules, deduplicating by full
selector and disposition. `reconcileSPDPolicies` and `installSPDPoliciesAtStart`
reconcile, roll back on partial install failure, and report failed undo
divergence under `doctor-ipsec-spd-undo-incomplete` across the full projected
set for each named entry.

<!-- source: internal/component/ike/ipsec/policy_group.go -- MaxSPDPolicyPairs, resolutionIsNobody, resolutionRepresentedFamilies -->
<!-- source: internal/component/ike/ipsec/spd_policy.go -- parseSPDPolicy, SPDPolicy.EffectivePairs -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdEntryPolicies, reconcileSPDPolicies, installSPDPoliciesAtStart -->
<!-- source: internal/component/ike/engine/spd_order.go -- spdOrderRefusals -->

MOBIKE migration policies come from the same Child SA policy set, less the outbound
forward and delivery entries, which name no endpoint to move (`childMigratedPolicies`).
Inbound and forward templates move from remote to local; outbound templates move
from local to remote. The transaction retains each direction's owner and restores
all three on rollback. An unnamed internal direction raises a `BUG` panic before
migration proceeds.

`unmatchedPolicies` (`engine/unmatched.go`) is the catch-all of RFC 4301 Section
5: wildcard selectors at `PriorityUnmatched`, the largest u32 the kernel
holds (mapped to `math.MinInt32` on VPP), so they are searched last. XFRM
installs IN and OUT and explicitly sets the namespace FWD default; the optional
backend strategy above explains its ownership and restoration. VPP declares
`CatchAllSupported() == nil` and `CatchAllUnavailable: false` for its bound WAN
SPD, installing IN and OUT (`omitsCatchAllForward` skips `SADirFwd` when
`RequiresPolicyInterface() && !RequiresForwardPolicy()`). Other backends receive
the builder's three-direction policy set. Ze establishes the final disposition
rather than inherits the kernel's initial accept default. A DISCARD catch-all
that is not installed is never a warning: config verify refuses `unmatched
discard` when the loaded backend's `CatchAllSupported`
(`dataplane.CatchAllInstaller`) says no, or when no dataplane is loaded, and
`installUnmatched` returns an error for a discard install that fails, which
fails a reload before the cookie threshold or any peer changes. The operator's
entries have changed by then, because a reload reconciles them first, so the
refused commit leaves its own entries in the dataplane. A BYPASS catch-all that is not installed fails a reload the same way
(no dataplane, no XFRM, a failed install), because without the entry an inbound
packet meets no SPD-I entry at all (RFC 4301 Section 5.2). The daemon's start
is never refused for a failed install, of either disposition: it installs what
the dataplane accepts, logs the rest at Error and `ze doctor` reports the
catch-all not in force (the decision "A catch-all that fails to install at boot
follows the start-up rule" above). Only a start with no dataplane loaded is
refused. On upstream VPP no inbound entry judges cleartext at all, catch-all or
not, because VPP's SPD never examines it. Ze provides that verdict through VPP
patches `0106` and `0109` (Decisions, option B; built and proven on real VPP,
`third_party/vpp-patches-v26.06/README.md`, implemented under
`spec-ipsec-vpp-policy-interface`; operator selection via
`vpn ipsec backend vpp` under `ze_vpp` landed in `spec-ipsec-dataplane-selector`,
and bound-WAN catch-all enforcement landed in
`spec-ipsec-spd-final-discard-vpp-ospf`).

The catch-all sits at if_id 0, and a `vti bind` peer's Child SA policies sit at
its XFRM interface's if_id (`resolveIfID`). Linux keeps one database per if_id
(RFC 4301 Section 4.4.1's multiple SPDs) and looks a packet up at if_id 0 before
it reaches the interface: IPv6 host output in `ip6_dst_lookup_flow`, with the
flow's oif still 0; IPv4 host output with `flowi4_oif` already the route's
device; forwarded traffic in fwd and out with the oif from the route
(`decode_session4`, `decode_session6`). Only `xfrmi_xmit` looks it up again at
the interface's if_id. Before that it would meet a DISCARD catch-all, or under either
value the hold of a policy-based tunnel that is down. So `xfrmInterfaceExemptions`
(`engine/unmatched_xfrm_interface.go`) is the SPD selection function the section
requires of a multi-SPD implementation: for each bound interface, BYPASS entries
at if_id 0 and `PriorityUnmatchedXFRMInterface` (just before the holds, below
every operator order and Child SA policy), out and fwd for both families with
the selector ifindex set to the interface, and under a DISCARD catch-all out from
each IPv6 address it holds. Under `unmatched bypass` an IPv6 packet of the router
itself has no such entry, so a hold that names it drops it.

Each bound interface's SPD also gets its own final entries (RFC 4301 Sections
4.4.1 and 5.2): `interfaceSPDCatchAll` uses the same generic builder as
`unmatchedPolicies`, and the installer omits its FWD entry when the backend
uses the namespace default. IN and OUT remain for both families at the
interface's if_id and `PriorityUnmatched`, below
the interface's Child SA policies at `PriorityChildSA`. It is DISCARD under both
values of `unmatched`: an XFRM interface has no cleartext path, since
`xfrmi_xmit` drops a packet whose lookup returns no state and
`__xfrm_policy_check` rejects a tunnel-mode packet a template-free entry matched,
so a BYPASS there would be listed as bypass while the kernel drops. The if_id
comes from `boundInterfaceIfID`, the resolution `resolveIfID` uses for the Child SA
policies, which refuses 0 (the node-wide SPD, and what a metadata-mode interface
reports). A backend that binds a single WAN SPD (`RequiresPolicyInterface`, VPP)
or whose `CatchAllSupported` answers `dataplane.ErrNoNodeWideSPD` keeps no XFRM
`if_id` SPD: `placeXFRMInterfaceEntries` checks `dp.RequiresPolicyInterface()`
first and skips XFRM interface entries cleanly without logging
`warnNoInterfaceCatchAll`.

`planXFRMInterfaceEntries` reads the interface through the iface resolver
(`readXFRMInterface` calling `iface.ResolveForBackend("kernel", name)` and
`Binding.KernelIndex()`, plus `iface.Addresses`) and its if_id, and answers each entry
with its `dataplane.PolicyRole`: `interface-catch-all` always,
`interface-exemption` only under DISCARD. It keeps the held entries of an
interface whose read fails, the exemptions only while the catch-all still
discards. `installXFRMInterfaceEntries` installs by role, the interface
catch-all before the exemptions, and `pruneXFRMInterfaceEntries` removes in the
reverse order. An interface catch-all the backend refuses is an error
`installXFRMInterfaceEntries` returns, and `applyConfig` returns it as it does
`installUnmatched`'s: the interface's SPD would have no final entry, and
`__xfrm_policy_check` accepts an unmatched inbound packet whose secpath holds
only transport-mode or offloaded states. No exemption of that interface is
installed in the same pass, so nothing is handed to the SPD that lacks its
final entry. The address worker has no commit to refuse, so it records the refusal
for `ze doctor`, logs one cause once, and tries the entry again every 10 seconds
(`followXFRMInterfaces`, `retryInterfaceFinalEntries`). That holds for Linux XFRM,
the one backend with an SPD for each if_id; VPP keeps no interface entry to try
again. `applyConfig` installs new entries before re-asserting the node
catch-all on a reload and prunes stale ones after it; the address worker
(`followAddress`, on `addr-added`, `addr-removed` and `created`) rebuilds them,
and `releaseSPD` removes them through the SPD ledger after the Child SA policies
(`stopAllPeers` ran first) and before the node catch-all.
<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- readXFRMInterface, planXFRMInterfaceEntries, placeXFRMInterfaceEntries, followXFRMInterfaces -->
<!-- source: internal/component/ike/engine/final_entry_retry.go -- retryInterfaceFinalEntries -->
<!-- test: internal/component/ike/engine/final_entry_retry_interface_test.go TestAddressEventRecordsARefusedInterfaceFinalEntry -->

The IPv6 source entry would also pass a packet from that address routed out of
another interface, so under DISCARD each source address gets a tunnel-source
guard (`source_guard.go`), and `installXFRMInterfaceEntries` installs a source
entry only for an address `sourceGuards.install` answers as guarded. The guard
is three kernel objects: the nft table `ze_ipsec_source_guard` (applied with
`firewall.ApplyTables`, so a table the firewall refuses does not block the other
owners; one postrouting chain, per address a pass term for
its own device, a pass term for a packet entering an IPsec transform
(`firewall.MatchIPsecTransform`, nftables `rt ipsec exists`) and a drop term for any
other device), one `iprule.Source` rule per
address at `iprule.IPsecSourceGuardPriority`, and one table per interface from
`iprule.IPsecSourceGuardTables` holding `unreachable ::/0` and a device route
for every IPv6 remote selector of a Child SA at the interface's if_id, from
every negotiated pair and not only the first that `TSRemote` holds
(`childRemotePrefixes`; `guardTunnelRoute`, called beside `emitRouteAdd` and `emitRouteRemove`; routes
carry `rtproto.IPsecSourceGuard`). Install runs the nft table, then routes,
then rules, between the interface catch-alls and the exemptions; prune runs
after the exemptions and before the interface catch-alls, so no source BYPASS
is ever live without its guard. The rule steers a packet whose socket chose the
tunnel source (`ip6_dst_lookup_tail` looks the route up with the source set);
when the kernel picks the source it keeps the route found with none, and the
An nftables drop stops it. A packet routed into the interface meets postrouting a second
time in `xfrm6_output`, on its way into the Child SA, with the bundle's outer
device (Linux name `eth0`) as its output device; the transform term passes it, because it
leaves encrypted. Without that term the drop took every IPv6 packet from the
tunnel address into the tunnel: `vti0` counted a transmit error with no carrier
error and the outbound SA encrypted nothing. A guard address that is also a peer's IKE local address is
skipped with a warning, and the same configuration is refused at verify
(`refuseTunnelAddressAsIKEEndpoint`). A source rule or an nftables publish the kernel
refuses is logged at Error and kept in the guard's own record
(`sourceGuards.ruleRefused` per interface and address, `publishRefused` for
the table), because the source BYPASS it holds back never reaches the
dataplane and so never reaches `interfaceExemptionRefused`. The
`ipsec-source-guard` doctor check reports each address it leaves unguarded
under `doctor-ipsec-source-guard-missing`, with the cause and fix of the same
classifier (`sourceRuleRequest`, `nftRequest`); the pass that installs the
step, or the prune that drops the address, clears it.
<!-- source: internal/component/ike/engine/doctor_source_guard.go -- answerSourceGuard, sourceGuards.findings -->
<!-- source: internal/component/ike/engine/source_guard.go -- sourceGuards.install, sourceGuards.prune, sourceGuards.publishHeld -->


Ze's SPD is one unit. `applyConfig` installs the catch-all first; engine start
installs nothing. What the exit does depends on how the engine ends
([ipsec-7](ipsec-7-ikev2-engine.md#what-an-end-of-the-engine-does-with-the-rules)):

- **All goes:** an announced stop on the Linux kernel, a deleted `vpn ipsec`, and an engine
  that was never in service and found no old rules. The exit stops every peer, removing its
  Child SA (`stopAllPeers`), then `releaseSPD` removes the operator's entries, and the
  catch-all LAST. So no Ze entry is in force without the final entry beneath it. Afterwards
  Ze holds no SPD entry and no SA: it is not acting as an IPsec implementation then (owner
  decision 2026-10-20).
- **The rules stay:** every other end, and each stop on VPP. They drop the traffic of the
  tunnels until the next engine has its own in ("The rules that outlive ze", below). For VPP
  this is the owner's decision of 2027-01-01. Linux follows the same design rule
  ([core design](../core-design.md#design-decisions)).

In `releaseSPD`, a removal that fails (anything but ENOENT, another peer's ownership refusal, or
`dataplane.ErrNotSupported`, the backend's answer for an entry it cannot hold, such
as a node-wide entry on VPP) leaves its entry in the SPD ledger (`removeZePolicy`,
`spd_left.go`), which every Child SA policy, Child SA install rollback, bypass and
operator removal reports to; `releaseSPD` then keeps
the catch-all beneath the entries left and logs them at Warn, each written as
the command the engine's backend names for removing it (`warnSPDLeft`,
`spdLeftover.describe`, `policyDeleteCommand`): on XFRM the exact
`ip xfrm policy delete` command, every selector field included, and on VPP the
`vppctl ipsec policy del` line for the SPD entry the backend recorded. The whole shutdown runs in `runEngine`'s
deferred cleanup for a clean and an error return alike: `reEstablishFn` is
cleared and the IKE sockets closed after the peers stop and before the release,
so no session can install a policy behind it. This lifetime is the IKE engine's
SPD only: OSPFv3 RFC 4552 manual keying (`internal/plugins/ospf/ipsec_install.go`)
installs its own per-interface protocol-89 `PolicyRoleOSPFCatchAll` final
`DISCARD` entries (`buildIPsecCatchAll`, `PriorityUnmatched`) first after
protecting the socket and removes them last (`uninstallLocked`) via
`policyOwners` (`yield` / `takeOver`, `sharedPolicyKey` with `role`),
outside IKE's `releaseSPD`. The engine records whether a configuration reached the
SPD writers (`spdApplied`). An SDK startup failure before that removes nothing, so a
pre-existing policy it never managed survives.

**Owner decision, 2026-11-19: the IKE bypass is per socket.** Ze's IKE bypass
is a pair of per-socket XFRM policies on each of Ze's own IKE sockets, as
strongSwan's is, and the node-wide any-address UDP port 500 and 4500 bypass is
gone. The node-wide out entry also matched a packet forwarded from a protected
host with source port 500 or 4500, and sent it in clear where the tunnel should
carry it. A per-socket policy matches only traffic of the socket it is set on,
so it exempts Ze's own IKE and nothing it forwards ("The IKE bypass is on Ze's
own IKE sockets", below).

BYPASS and DISCARD are TEMPLATE-FREE: neither hands traffic to a transform, so
neither names a mode, a tunnel endpoint pair or a reqid, and both are built
before every template check in `xfrmPolicyFromParams`. `SPAction.isTemplateFree`
is what asks the question, rather than each site testing one constant: a check
written as `Action == SPActionBypass` reads a discard as a protect policy and
then demands tunnel endpoints it must not carry. The one exception on Linux is the
optional template of the outbound forward entry, which asks for no SA either (Decisions).

`xfrmPolicyAction` and `vppSPDAction` never default. The two kernel actions are
opposites, so a default is a coin toss between passing and dropping the
operator's traffic, and a backend that cannot express a disposition refuses the
install rather than substituting another.

The operator's entries are reconciled by `reconcileSPDPolicies` on a reload and
by `installSPDPoliciesAtStart` on the daemon's first apply. The reload is all
or nothing: the entries reach the backend in their order, lowest first, then by
name (`spdInstallOrder`); the new form of an edited entry goes in before its old
form comes out, and a form whose selector did not change is replaced in place by
the upsert (the database holds one entry per selector, `spdSelector`), so a
discard entry holds through the edit. An install the backend refuses takes back
everything that call wrote, restoring a replaced form in place and removing a
new one, and returns an operator error naming the entry, the backend's answer and
`commit`, which fails the apply before the catch-all is re-asserted, so the
running SPD and disposition stay as they were (RFC 4301 Section 4.4.1, "MUST
allow creation of entries"). The start is never refused (owner decision
2026-11-19): it installs each entry whole or not at all, logs a refused one at
Error and records it for the `ipsec-spd-install` doctor check, and the next
accepted reload installs it, because it is absent from `installedSPD`. On each
backend, VPP included, the address worker also tries it again every 10 seconds
while the node-wide catch-all is in (`finalEntryRetryDue`,
`retryRefusedSPDPolicies`), and logs one cause once. On VPP, while the bind of the
WAN interface is refused, the timer tries that bind first. A step that fails on
the way (the undo cannot restore or remove a policy, or an accepted reload cannot remove an entry's previous form) is logged and answered
as a divergence of its selector (`spdReconcile`); `recordSPDReconcile` keeps it
until a later reconcile settles that selector, and `ipsec-spd-install` reports
it under `doctor-ipsec-spd-undo-incomplete` with its direction, selector,
priority, the backend's answer and the same restart (`spdInstallFixRestart`). A
kernel that answers it has no XFRM (`isXFRMUnsupported`) refuses an entry as any
other refusal does: the start records it, and a reload fails. Taken for "nothing to do", that answer would record as
installed a bypass the kernel does not hold, and the DISCARD that a timed retry
installs once the kernel accepts would cut the traffic the bypass lets through.
`verifySPDOrder` (`spd_order.go`) refuses at commit two
operator entries, or an entry and a policy-based peer at its `policy-priority`
(or, for a tunnel-mode peer, at the rank one below it, where its outbound forward
entry sits), that overlap (`dataplane.PolicySelectorsOverlap` over
the installed projections, the transit decisions below included) at one rank, and
two entries that install one selector, transit gates included. It refuses the
same way an operator entry and a policy-based peer that install one selector in
one direction, whatever the order and the `policy-priority`
(`spdSharedKernelPolicy`, `spdPeerSelectorRefusal`, judged by
`dataplane.PolicySelectorsEqual`), unless the ledger lets one of the two wait
(`PoliciesMayShareSelector`): the kernel would hold one of the two, so the
entry would replace the peer's PROTECT policy. The fix it
names is `delete vpn ipsec policy <name>`. The start logs the
same pairs at Error (`warnSPDOrderAtStart`). The verifier runs with no dataplane,
so it judges the XFRM set on Ze's kernel, a port-scoped bypass's forward entries
included (`spdJudgedPolicies`): on VPP, or for such a bypass on a kernel without
capability bit 3, a pair that meets only in FWD is refused although neither
forward entry would be installed.

### The rules that outlive ze

The Linux kernel and VPP both keep the IPsec rules of a ze that is gone. After a kill nobody
took them out. After a planned restart, or an end that nobody announced, Ze leaves them on
purpose (`RulesLeaver`). The next engine finds them and takes them over (`TunnelTakeover`).

| Between two engines | After a kill | After an end that leaves the rules |
|---------------------|--------------|------------------------------------|
| Linux: the policies | Stay | Stay, but not the entries of the XFRM interfaces. An IPv6 one depends on a firewall table that leaves with Ze, and the interface drops a packet without an SA by itself |
| Linux: the SAs | Stay, and the tunnels carry traffic until the SAs expire | Go. The tunnel entries then drop, and no key outlives its engine |
| VPP: the SPD, its binding, the entries and the SAs | Stay | Stay, because a tunnel entry needs its SA there. The tunnels carry traffic on |
| An entry of OSPFv3 | Stays | Is the OSPF plugin's, and is not touched |

After `LeaveRules` the backend answers nil to each removal of something that stays, and
changes nothing. The gate is in the backend, because the sessions, the dispatch goroutine and
the owner loops all remove policies. So the line `child-sa: removed` has the attribute
`policies-asked-out`, which does not say that they went.
<!-- source: internal/component/ike/dataplane/leave_rules.go -- RulesLeaver -->
<!-- source: internal/component/ike/dataplane/leave_rules_linux.go -- LeaveRules, LeaveOldRules, ruleStaysLocked -->
<!-- source: internal/component/ike/dataplane/vpp_leave_rules.go -- LeaveRules, LeaveOldRules, endRulesLocked -->
<!-- test: internal/component/ike/dataplane/leave_rules_linux_test.go TestKernelRulesStayAfterLeaveRules, TestKernelSAGoesAfterLeaveRules -->
<!-- test: internal/component/ike/dataplane/vpp_leave_rules_test.go TestVPPRulesStayAfterLeaveRules, TestVPPNeverInServiceGivesBackWhatItFound -->

#### The takeover on the Linux kernel

The kernel holds one policy for each selector, direction and `if_id`. So a new rule with the
selector of an old one replaces it in one request, and only the others have to be removed:

| Step | Who | What |
|------|-----|------|
| 1 | `HoldTunnels` | Lists the policies in [Ze's index range](#whose-a-policy-of-the-kernel-is) and the SAs that they name, and deletes those SAs. Only a kill leaves any. They go first, because a new hold can replace the one policy that names an SA |
| 2 | The engine | Installs the final entry and the operator entries |
| 3, round 1 | `RemoveOldPasses` | Removes each old entry that lets packets pass and has no successor |
| 4 | The engine | Installs the holds |
| 5, round 2 | `SettleOldRules` | Removes the old tunnel entries that have no successor |
| 6, round 3 | `SettleOldRules` | Removes the old entries that drop and have no successor |

Round 1 comes before the holds for this reason: a new hold takes the place of the old tunnel
entry on its selector, and ranks last. An old `bypass` that stood behind that tunnel would
then meet the packet first, and pass it.

An old entry has a successor when the ledger of this engine has an entry on its selector
(`policyOwners.wants`). The index cannot say it: a policy keeps the index of the one that it
replaces.

| What stands in the way | What Ze does |
|------------------------|--------------|
| The kernel does not list the policies or the SAs | The takeover waits, and no rule of IPsec goes in. Ze cannot tell which of two things is true: old rules are there and decide, or there are none and traffic leaves in the clear. The message says both. For a missing `CAP_NET_ADMIN` it gives the command that grants it |
| A kernel without XFRM | It has no old rules, and the start goes on |
| Another Ze has [the sign](#the-sign-that-an-engine-uses-the-rules) | The takeover waits. Ze changes no rule of the other one, also not at its own stop. The guard of an XFRM interface waits as well, and the pass that ends the wait makes a full round over these interfaces |
| The first commit with `vpn ipsec` is refused before the engine is in service | Every old rule comes back (`LeaveOldRules`), with a new index, because another policy can have the old one by now. On VPP an old tunnel entry comes back as one that drops, because its SA is gone |
| The kernel does not delete an old entry of round 1 | The takeover waits. Only a hold that would replace an old tunnel entry is held back, and that old entry drops its traffic. The hold of a new tunnel goes in |
| The kernel does not delete another old entry, or an old SA | The peers start. Ze reports it and tries again every 10 seconds |
| The kernel refuses a new operator entry | The old one on that selector stays until the new one is in (`kernelOldRules.wanted`) |
| The kernel refuses the final entry or a hold | Rounds 2 and 3 wait until it is in, because the old entry there is the only one |
| A delete answers "not there" | It counts as done |
<!-- source: internal/component/ike/dataplane/takeover_linux.go -- kernelOldRules, HoldTunnels, installWaitsLocked, RemoveOldPasses, SettleOldRules, removeOldPoliciesLocked, kernelNotListedError -->
<!-- source: internal/component/ike/engine/takeover.go -- settleOldRules, removeOldPassesAtStart -->
<!-- test: internal/component/ike/dataplane/takeover_linux_test.go TestSettlementRemovesWhatPassesFirst, TestOldBypassThatStaysHoldsTheOldTunnelsBack, TestOldEntryStaysUntilItsSuccessorIsIn, TestOldSAsGoBeforeTheFirstRule, TestKernelTakeoverWaitsForTheLists, TestForwardingDefaultAfterATakeover -->
<!-- test: internal/component/ike/dataplane/takeover_integration_linux_test.go TestLinuxTakeover, TestLinuxTakeoverKnowsEachSelector, TestLinuxTakeoverWithAChangedFile, TestTakeoverBesideARunningEngineInTheKernel -->

#### The takeover on VPP

VPP takes one SPD for each interface, so the next ze cannot put its own beside the old one. It takes the old one
over, found by Ze's numbers, and never unbinds it from an interface that VPP judges and that
the configuration still names. Without an SPD, VPP judges no packet, and protected traffic
would leave in the clear.

| Step | Who | What |
|------|-----|------|
| 1 | `findOldRulesLocked` | Reads the SPDs, the entries, the bindings and the SAs, and changes nothing |
| 2 | `bindPolicyInterfaceLocked` | Adds the IKE entries and the final entries. Binds where VPP does not judge yet. Another interface stays bound beside it |
| 3 | `HoldTunnels` | Puts a hold in for each tunnel that is away |
| 4 | The engine | Installs the operator entries |
| 5 | `SettleOldRules` | Removes each old entry that nobody asked for: what lets packets pass first, then the tunnel entries, then what drops. The SAs go last, and VPP is asked whether all of it is gone |
| 6 | `ReleaseOldInterfaces` | Takes the SPD off an interface that the configuration does not name, and then the IKE entries of its address |

An old entry with the same content as a new one is kept, and nothing is sent for it.

**Until step 3 is done the takeover waits** (`ErrTakeoverWaits`). Each old rule stays in
force, no operator entry goes in, and no peer starts. An operator `bypass` that went in
earlier could rank before the old tunnel entry. The engine tries again every 10 seconds.

| What stands in the way | What Ze does |
|------------------------|--------------|
| VPP gives no answer, or refuses a hold | The takeover waits |
| A second SPD beside Ze's | The takeover waits, and the message names the other SPD. VPP does not say which SPD an interface has (`## Facts`) |
| VPP refuses a final entry | The old one of that direction and family stays until the new one is in |
| VPP refuses to remove an entry or an SA | The peers start, and the next settlement tries it again |
| An entry that Ze cannot read | It stays, with the SA that it names, and is reported |
| The connection to VPP is lost before step 5 | The takeover starts again at step 1. `ownSPD` is set only by step 5, or when Ze made the SPD itself |
| A commit is refused after step 3 | The old rules decide again, with the running configuration. When VPP then refuses a hold, the takeover waits as before |

**A move to another interface has two steps.** `BindPolicyInterface` binds the new one and
leaves the old one bound. `ReleaseOldInterfaces` releases the old one, and the engine calls
it when nothing can refuse the commit any more
([ipsec-7](ipsec-7-ikev2-engine.md), "The release of the old interface"). In between the same
SPD judges both, so nothing leaves in the clear on either. A ze that is killed there leaves two
bound interfaces. The next one reads both, and releases the one that its configuration does not
name after the holds are in. A replay after a lost connection releases none.

An answer can be lost while VPP does what it was asked. So Ze does not trust its own record
for a hold: `HoldTunnels` lists the SPD once and sends what is missing. It also records a hold
before VPP answers, so that an undo takes out one that went in unseen. An old SA whose delete
nobody confirmed leaves the list of old SAs when a new SA gets its number (`allocSadID`).
<!-- source: internal/component/ike/dataplane/takeover.go -- TunnelTakeover, ErrTakeoverWaits, OldRules -->
<!-- source: internal/component/ike/dataplane/vpp_takeover.go -- vppOldRules, findOldRulesLocked, adoptOldSPDLocked, installWaitsLocked, SettleOldRules, removeOldEntriesLocked, removeOldSAsLocked -->
<!-- source: internal/component/ike/dataplane/vpp_binding.go -- bindingLocked, releaseOtherBindingsLocked -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- BindPolicyInterface, ReleaseOldInterfaces, followWANAddrsLocked -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppBackend.ownSPD, vppBackend.allocSadID -->
<!-- test: internal/component/ike/dataplane/vpp_takeover_test.go TestRefusedMoveKeepsTheOldInterfaceJudged, TestAcceptedMoveReleasesTheOldInterface, TestReplayReleasesNoInterface, TestKilledMoveLeavesTwoInterfaces -->
<!-- test: internal/component/ike/dataplane/vpp_takeover_test.go TestTakeoverUsesZesOwnSPD, TestTakeoverRefusesBesideAnotherSPD, TestKilledTakeoverIsRepeated, TestLostConnectionStartsTheTakeoverAgain, TestRefusedHoldAfterARefusedCommitWaits, TestLiveSAIsNotDeletedAsAnOldOne -->

### Whose a policy of the kernel is

The kernel stores no writer with a policy, and a policy outlives the process that wrote it. But
it lets the writer choose the index of a policy, and keeps that index. So each policy of Ze's
IPsec gets an index from 1000000000 to 1999999999 (`PolicyIndexFirst`, `PolicyIndexLast`). The
kernel counts its own indexes up from 8, so the two do not meet. The low three bits of an index
are the direction, so Ze counts in steps of 8.

| What happens | The index |
|---|---|
| Ze writes its first policy | Ze lists the kernel once, and starts above the highest index of the range |
| A policy of Ze replaces another one of Ze (a rekey, a hold in the place of its tunnel) | The index of the first stays, which is one of Ze |
| A policy of Ze replaces that of another program on the same selector | The index of the other program stays. The command below does not see such a policy |
| Another program updates the policy of a killed ze, on the same selector | The index of Ze stays, so the policy of that program looks like Ze's. The command below, and the removal of the package, take it out, and so does the next engine when its configuration has no entry on that selector. So run the command **before** you start another IPsec program |
| The range is used up | Ze lists the kernel again, and starts from the front past each index in use |

An entry of OSPFv3 goes through the same backend and gets no index of the range
(`markedRole` asks for the role). The OSPF plugin owns it, and removing it would end the
authentication of OSPFv3 and not that of a tunnel. So the command below leaves it.

The two ends of the range stay as they are in later releases, because the next ze can be
another release.

**An SA has no mark.** Nothing in it is free for Ze to choose: its SPI comes from a draw or from
the peer. An SA is Ze's when a tunnel entry of the range names its two endpoints, its protocol,
its mode, its reqid and its if_id. In transport mode the entry has no endpoints, and its
selector names the two hosts (`tunnelEntryNames`).
<!-- source: internal/component/ike/dataplane/policy_index_linux.go -- PolicyIndexIsZes, policyIndexes, markedRole, writePolicyLocked -->
<!-- source: internal/component/ike/dataplane/kernel_rules_linux.go -- findKernelRules, tunnelEntryNames -->
<!-- test: internal/component/ike/dataplane/policy_index_integration_linux_test.go TestPolicyIndexSurvivesInTheKernel, TestBackendMarksItsIPsecPoliciesAlone -->
<!-- test: internal/component/ike/dataplane/kernel_rules_linux_test.go TestPolicyIndexGoesAroundPastThoseInUse -->

### The sign that an engine uses the rules

An engine with the kernel backend listens on the abstract UNIX socket `@ze-ipsec-kernel-rules`
from the load of the backend to its close (`SignRules`). The close gives it back also when the
rules stay, because no engine uses them from then on. The kernel keeps such a name for each
network namespace, as it keeps the policies, and frees it when the process ends, also when it
was killed. So a ze of another configuration folder is found too, and one in another network
namespace is not. OSPFv3 alone loads the backend without the sign.

| Who | What it does with the sign |
|---|---|
| The command below | When it is taken, the command changes nothing. When there are rules and nobody has it, the command first watches for 5 seconds whether somebody takes it (`RulesWatch`), and then changes nothing either. Otherwise it takes the sign, and holds it until it is done |
| An engine that starts | Takes it before its first rule. When it is taken, the engine waits up to 5 seconds. What it does then depends on who has it (next two rows) |
| The same, and another Ze has it | The takeover waits (`rulesInUseLocked`). The rules in the kernel are those of a running engine and not old ones. So this engine writes nothing, removes nothing, also not at its own stop, and starts no peer. The log and `ipsec-takeover` name the process. It looks again every 10 seconds, and goes on when the other one has ended. It takes the name itself before it lists the rules (`RulesSign.take`), so an engine that comes back in between waits. A restart of the other one counts as its end: this one can take over, and the other one then waits |
| The same, and any other process has it | Goes on without the sign, takes the old rules over and logs a warning. So no other user of the host can stop IPsec by taking the name |
| An engine without the sign | Tries again every second until it has it or its backend closes, and logs when it has it. The goroutine belongs to the sign (`RulesSign.run`), so nothing else in the engine can make it late |
| A commit that changes `vpn ipsec backend` to the kernel | Waits for it while the old rules still stand |
| `ze doctor` | Asks who has it, and takes nothing |

**An engine can run without the sign for a moment:** another process had it at the start, and ends.
A removal at that moment would take the rules of a running engine, and the traffic would leave
in the clear. So the command watches longer than the engine needs to take the sign, and the
traffic is dropped for these 5 seconds more.

**A removal gives way to an engine that starts.** It works with the sign for 4 seconds at most
(`rulesWorkMax`), and looks at the clock before each change of the kernel. The engine waits for
5 seconds, so it gets the sign before it gives up, and writes its first rule after the last
delete. A removal that stops so answers as after a refusal half way: what went, and that the same
command goes on with the rest. What is left still drops.

The bind asks for no privilege, so the name alone proves nothing. The kernel says which process
and user listen (`SO_PEERCRED`). A holder that is root, the user `ze`, the user in `ze.user` or
the user who asks is taken for a Ze. Beside any other one the command refuses too, and the
doctor says that it cannot tell. Both name the process and its user.

| Case | What happens |
|---|---|
| An engine runs as a user that is none of these four, for example a ze that somebody started by hand from another account | It counts as any other program: the command refuses, and names it. A second engine that starts beside it takes its rules for old ones, and removes those that its own configuration does not have |
| A program binds the name and does not listen | The command cannot take the name, so it refuses and can name nobody. The doctor can connect to nobody, so it sees no holder and reports the rules as unused. An engine that starts sees no holder either, and goes on without the sign |
<!-- source: internal/component/ike/dataplane/takeover_linux.go -- rulesInUseLocked, removalWaitsLocked, kernelInUseError -->
<!-- test: internal/component/ike/dataplane/takeover_in_use_linux_test.go TestTakeoverWaitsBesideARunningZe, TestTakeoverDoesNotWaitForItself -->
<!-- source: internal/component/ike/dataplane/rules_sign_linux.go -- takeRulesSign, findRulesHolder, watchRulesSign, describeHolder, AwaitRulesSign, RulesSign.run -->
<!-- source: internal/component/ike/engine/apply.go -- loadBackend, applyReloadWithBackendSwitch -->
<!-- test: internal/component/ike/engine/rules_sign_test.go TestBackendSwitchWaitsBeforeTheOldRulesGo -->
<!-- test: internal/component/ike/dataplane/kernel_rules_linux_test.go TestEngineGetsTheSignAfterTheOtherHolder, TestCloseEndsTheTriesForTheSign, TestRemovalStopsAtItsLimit -->
<!-- test: internal/component/ike/dataplane/kernel_rules_integration_linux_test.go TestEngineWaitsForTheRemoval -->
<!-- test: internal/component/ike/cmd/hold_remove_integration_linux_test.go TestHoldRemoveRefusesBesideTheEngine, TestHoldRemoveRefusesWhenTheEngineTakesTheSignMeanwhile -->

### Rules that no IPsec of this ze uses

**On the Linux kernel** the rules of a ze that was killed, or that ended without an announced
stop, stay in force. The next engine takes all of them over, and removes those that its
configuration does not ask for. Nobody owns them while no engine follows: ze does not start
again, or runs without IPsec on the kernel. They then drop traffic without an engine. Ze leaves
them alone, for the reason given for VPP below.

The check `ipsec-old-kernel-rules` reports them as `doctor-ipsec-old-rules-kept`, in `ze doctor`
and in `ze show doctor`, when the range has a policy and nobody has the sign. It runs before the configuration is read,
because the runtime checks run in a daemon alone. It gives the start
of ze, or the correction of `vpn ipsec`, first, and the command second. Without the right to
read the policies `ze doctor` says so, with severity `info`, and names `sudo ze doctor`. A daemon
without that right says nothing here, because the person who asks it cannot give it the right.

`sudo ze ipsec hold remove` takes the rules out. It needs no daemon and reads no configuration
(`RemoveKernelRules`):

| Order | What goes | Why then |
|---|---|---|
| 1 | The policies that let packets pass, the outbound forward entries among them: an optional template counts as none (`asksForSA`) | A packet must not meet one after the entry that stood before it left |
| 2 | The SAs that a tunnel entry names | Without its SA the entry drops. Without the entry nothing says any more that the SA is Ze's |
| 3 | The tunnel entries | |
| 4 | The forwarding default of the namespace becomes `accept` | The rules that are left lead a second run here when this fails |
| 5 | The policies that drop | |

The first refusal of the kernel ends it, with the list of what went. The same command goes on
with the rest. Under `unmatched discard` that can close the operator's own way in: his `bypass`
went in round 1, and the final entry still drops. So the help and the guide name the console.
The answer says when the forwarding default changed (`forwarding-default`). A kernel that does
not know the request for it forwards by default, so the command goes on. A policy or an SA that is not there any more counts as gone. When the range has
no policy, the command changes nothing, the forwarding default included, because nothing then
says that the value is Ze's. An SA that no policy names stays: a kill between two installs
leaves one, and nothing says whose it is.

The removal of the `.deb` or `.rpm` package runs the command after it stopped `ze.service`, and
goes on when it refuses. An upgrade does not run it.
<!-- source: internal/component/ike/dataplane/kernel_rules_linux.go -- RemoveKernelRules, checkOldKernelRules -->
<!-- source: internal/component/ike/dataplane/register_kernel_rules_linux.go -- init -->
<!-- source: internal/component/ike/cmd/hold_remove.go -- runHoldRemove, holdRemoveRefusal -->
<!-- source: internal/le/build/release/scripts/preremove.sh -- ze ipsec hold remove -->
<!-- test: internal/component/ike/dataplane/kernel_rules_integration_linux_test.go TestHoldRemoveTakesZesOwnAlone, TestHoldRemoveTakesAPolicyWrittenOverOneOfZe -->
<!-- test: internal/component/ike/dataplane/kernel_rules_linux_test.go TestRemovalAndTheForwardingDefault, TestDoctorReportsKernelRulesThatNobodyUses, TestDoctorReportsNoRulesOfAnEngineThatStarts -->
<!-- test: internal/component/ike/cmd/hold_remove_test.go TestHoldRemoveAnswersWhatWent, TestHoldRemoveChangesNothingOnAMistake, TestHoldRemoveSaysWhyItRefuses -->
<!-- test: internal/le/build/release/scripts_test.go TestPackageRemovalTakesTheIPsecRulesOut -->

**On VPP:** when the next ze runs no IPsec on VPP, nobody takes the old rules over. `vpn ipsec` was deleted,
or names another `backend`, or the start left it out because of a mistake in it. Ze then leaves
the rules alone. They judge packets until somebody takes them over or VPP ends, so the traffic
of the old tunnels does not leave in the clear, and other traffic there can be dropped.

Ze does not remove them, because it cannot be certain that the operator wants no tunnel any
more. A start after a downgrade, a pushed configuration that was set aside, and a reload that
was refused after every plugin committed each look like a deleted `vpn ipsec`. Thomas decided
this on 1 January 2027. Offered "Ze leaves them alone. `ze doctor` reports them and gives the
command that removes them, which restarts VPP", he answered: "1 A".

The check `ipsec-old-rules` reports them as `doctor-ipsec-old-rules-kept`. At each answer it asks
VPP for Ze's SPD, and whether a backend for VPP is loaded (`vppBackendLoaded`). So it also finds
the rules of a VPP that came late, and those that a closed backend could not remove. It waits at
most 2 seconds for VPP, and says nothing when VPP does not answer.

The finding has two ways out, and the wrong one leaks. A restart of Ze or VPP ends the rules, so
the traffic of a wanted tunnel can leave in the clear. Therefore the fix names the correction of
`vpn ipsec` first, and the restart of VPP only with its condition.
<!-- source: internal/component/ike/dataplane/vpp_leftovers.go -- checkOldVPPRules, vppBackendLoaded -->
<!-- source: internal/component/ike/dataplane/register_vpp_leftovers.go -- init -->
<!-- test: internal/component/ike/dataplane/vpp_leftovers_test.go TestDoctorReportsRulesThatNobodyUses, TestDoctorReportsNoRulesInUse, TestSilentVPPDoesNotHoldTheDoctorUp -->

### The hold of a tunnel that is away

A hold is an entry that drops, with the role `tunnel-hold`. It stands for one configured peer
in one direction, from the takeover until the tunnel of that peer is back. It has the
`policy-priority` of its peer, and covers what an old entry and a configured selector of the
peer have in common. So the traffic meets the same operator entries before and after the
tunnel is back.

VPP keeps no name of a peer. An old entry gives a hold to each peer that it can belong to:

| Old entry | Whose hold |
|-----------|------------|
| A tunnel entry whose SA runs to the address of a configured peer | The peers with that address, and those whose address Ze does not know, when a selector overlaps |
| Any other tunnel entry | Every peer whose selectors overlap |
| One that drops, and that `vpn ipsec policy` still has | Nobody's. It is the operator's entry and stays one. A hold made from it could rank before the entry that lets a person in |
| Another one that drops | Every peer whose selectors overlap. It can be the hold of an earlier takeover |
| One that lets packets pass, and a final entry | Nobody's |

**A hold ends when the tunnel of its own peer is in force**, with every entry of the Child SA
in, or when a commit leaves that peer nothing of what the old entry covered. When an old entry
can belong to several peers, the tunnel of another one ends a hold too, if it replaces the hold
(`vppTunnelReplaces`): it covers the whole hold, and it ranks at the hold or before it. A tunnel
that ranks behind does not count. Example: the hold has rank 1000, the other tunnel 2000, and
an operator `bypass` for ICMP 1500. Without the hold a ping would meet the `bypass` and leave
in the clear.

A commit makes the holds again from its configuration before its operator entries go in. The
earlier holds stay until the commit is accepted.
<!-- source: internal/component/ike/dataplane/vpp_holds.go -- HoldTunnels, vppPossibleOwners, vppHoldsOf, vppTunnelReplaces, originsBesideLocked, installHoldLocked, TunnelInForce -->
<!-- source: internal/component/ike/engine/takeover.go -- heldPeersOf, operatorPoliciesOf, tunnelInForce -->
<!-- test: internal/component/ike/dataplane/vpp_takeover_test.go TestHoldFindsItsPeer, TestHoldCoversWhatTunnelAndPeerShare, TestOverlappingPeersEachKeepTheirHold, TestHoldFollowsTheCommit, TestHoldIsDecidedByWhatVPPLists, TestConfiguredDropIsNoHold -->
<!-- test: internal/component/ike/engine/takeover_test.go TestHoldEndsWithItsTunnelOrPeer, TestCommitCheckCoversEveryHold -->

### The holds

On the Linux kernel each policy-based tunnel has a permanent entry that drops its traffic,
the hold (role `tunnel-hold`). It is in the kernel's OUT lookup at if_id 0 for as long as the
peer is configured. While the tunnel is up the hold decides only what the far end narrowed
away. While it is down the hold drops all of it. A forwarded packet meets FWD and then OUT, so
one entry in OUT stops it.

Every hold has one fixed rank, and so has every delivery entry. So no rank depends on which
other peers exist, and a commit that adds a peer touches no running tunnel.

| Rank in OUT, lower first | Entry |
|---|---|
| 1 to 2147483647 | The tunnels and the operator entries, as configured |
| 4294967290 (`PriorityUnmatchedXFRMInterface`) | The exemption of an XFRM interface |
| 4294967291 (`PriorityTunnelHold`) | The holds |
| 4294967292 (`PriorityTunnelDelivery`) | The delivery entries |
| 4294967293 (`PriorityTransitGate`) | The gates of an operator `bypass` |
| 4294967295 (`PriorityUnmatched`) | The final entry |

Two of these numbers are also marks on Ze's socket policies (`PriorityOSPFSocket`,
`PriorityIKESocket`). The two never meet: the kernel reads a socket's policy before the SPD,
and a listing shows it as one.

**Which selector has a hold** (`trafficOf`, `peerHolds`):

| The peer has | Its hold, from local to remote, with protocol and ports |
|---|---|
| A `traffic-selector` | One for each pair of prefixes |
| A `virtual-ip-pool` and no `traffic-selector` | One from every address to each range of the pool |
| Neither, or a `traffic-selector` with one prefix on both sides | None. Nothing says which hosts are behind the tunnel, and a hold would cut the router off from its own network. This is an unnamed tunnel |

A peer with `vti bind`, one in transport mode and VPP have no hold.

**An apply** puts the holds in after the operator entries, because a new `bypass` can name
traffic that a new hold would drop, and before it stops or starts a peer. The hold of a peer
that left goes after that peer stopped. A hold that the kernel refuses refuses the commit,
which puts the operator entries back and takes the new holds out. A start records it under
`doctor-ipsec-spd-install-refused` and tries again every 10 seconds, as it does for a hold
that the kernel did not release (`installHolds`, `removeHolds`, `retryHolds`). An exit that
leaves no rule takes the holds out before the final entry (`releaseSPD`). At every other exit
they stay with the rest.

An apply that is refused after the holds went in gives them back to the running configuration
(`undoHolds`). A hold that the running configuration wants stays, also when the refused apply
put it in because the start could not.

**An ICMP error that a hold names.** An error that one tunnel brings can have addresses that
are in the hold of another tunnel. The hold is a BLOCK like an operator `discard`, so the
kernel then tries the tunnel of the return traffic that the error quotes
(["ICMP error messages"](#icmp-error-messages-carried-by-a-child-sa), K1 bit 6). The error goes
into that tunnel, or is dropped when there is none. It never leaves in the clear.

**A hold outlives a killed `ze` and a restart,** as every kernel entry of IPsec does. The next
start writes its own holds over those of the peers that it has. When the peer was deleted from
the configuration before that start, its hold has no successor, and the settlement removes it in
round 3, before the first peer starts. The traffic of that peer then follows the other entries.
When the kernel does not delete it, Ze tries again every 10 seconds. `ipsec-takeover` reports it
with the `ip xfrm policy delete` command that removes it, and the tunnels run on beside it.

**What a commit says.** All of it is a function of the configuration. VPP has the last row
alone.

| The configuration | The answer |
|---|---|
| A `discard` with an order behind a peer, for what the tunnel of that peer brings. The delivery entry is now behind it, so the packets arrive and are then dropped | Refused, also by `ze config validate` (`deliveredDiscardRefusals`). Ways out: a `local prefix` with the networks behind this router alone, or an order before every tunnel that brings or takes packets that the entry names, which also stops what the entry names and this router sends into a tunnel. For an unnamed tunnel it is a warning. A `discard` that a hold covers whole is not judged by this row, because its packets belong to a tunnel. The next three rows judge it |
| A `discard` that names nothing but what the tunnel of one peer brings for another peer, with an order between tunnels that name all of it. It stops none of these packets. An `out` half is tried in OUT and has to be before the peer that carries the packets on. An `in` half is tried in FWD, which holds the inbound entry of the one peer and the forward entry of the other, and has to be before both | Refused, also by `ze config validate` (`discardBetweenTunnelsRefusals`), with an order before every tunnel. A start goes on, logs the refusal as an error, and `ze doctor` reports it as `config-plugin-verify` |
| The same `discard` with an order behind all of these tunnels | The warning `ipsec-discard-behind-tunnels`, with the same order (`outrankedDiscardWarnings`). While both tunnels are up the entry stops nothing. While the one that carries the packets is down it can drop them. The hold of that tunnel does so too, but behind every `bypass`, so the `discard` can stop a packet that a later `bypass` would pass, and the message does not say that the entry can go |
| A wider `discard` between tunnels: it names other packets too, or one of the peers is unnamed | The warning `ipsec-discard-between-tunnels`. It says that the packets which the first tunnel brings or takes pass, counts the other tunnels before the entry, and names the order before all of them. Behind every tunnel such an entry is silent: there it says what to do with the packets that no tunnel takes |
| The remote side of one peer, the head office, covers both a network that a spoke reaches through this router and the spoke's own network | A warning with the `bypass` that keeps the spoke's way, `icmp-error-check false` for the head office, and the `policy-priority` of the spoke when it ranks behind (`coveredLocalWarnings`). It prints no prefix for that network, because the overlap Ze knows can cover the network of another tunnel. A head office that names no networks is warned about too: it takes the packets while it is up. It is one warning for each head office, with a few spokes and their count. One selector for each pair of spokes is silent |
| An unnamed tunnel, beside another one that can bring its packets, or under `unmatched bypass` | A warning, and the same from `ze doctor` (`unnamedTunnelWarnings`, `checkIPsecTunnelUnnamed`) |
| A tunnel that newly names the packets of the session that commits, its ports included, with no `bypass` in both directions before the peer. A `bypass` with a local port counts only for the port of the session. An unnamed tunnel names nothing, so Ze does not refuse it, although it takes the session when it comes up | A plain commit is refused, with `commit confirmed` and the `bypass` (`refuseTunnelOverSession`, one check of the [commit lockout guard](../config/yang-config-design.md)) |

The warnings have severity `info`, so the commit goes in.

The judgements of a `discard` compare each entry with each tunnel, and never with each pair of
tunnels: for one half of an entry, the first rank that takes a packet of it decides
(`discardJudge`). They share one function for the order that they name (`discardJudge.reorder`).
That order is before all tunnels that the entry meets. No other entry has it, and no other message
of the commit names it. When no such order is free, it is 2, and the tunnels with the ranks 1 and 2
make room. A peer that names a network as its two halves
names it whole. An earlier `discard` that stops all packets of an entry silences the last three of
the rows about a `discard`, and a commit gives one entry one warning.
<!-- source: internal/component/ike/engine/tunnel_hold.go -- trafficOf, peerHolds, tunnelHolds, installHolds, removeHolds, pruneHolds, retryHolds -->
<!-- source: internal/component/ike/engine/tunnel_hold_commit.go -- deliveredDiscardRefusals, coveredLocalWarnings, unnamedTunnelWarnings, checkIPsecTunnelUnnamed -->
<!-- source: internal/component/ike/engine/discard_between_tunnels.go -- discardJudge, outrankedDiscards, discardBetweenTunnelsRefusals, outrankedDiscardWarnings -->
<!-- source: internal/component/ike/engine/tunnel_hold_session.go -- refuseTunnelOverSession -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- PriorityUnmatchedXFRMInterface, PriorityTunnelHold, PriorityTunnelDelivery, PriorityTransitGate -->
<!-- test: internal/component/ike/engine/tunnel_hold_test.go TestHoldsOfAConfiguration, TestRanksDoNotFollowOtherPeers, TestWhatACommitSaysAboutHolds, TestCommitThatNamesItsSession, TestHoldsFollowAReload -->
<!-- test: internal/component/ike/engine/discard_between_tunnels_test.go TestDiscardBetweenTwoTunnels, TestDiscardBehindTheTunnelThatBrings, TestDiscardBetweenTwoTunnelsThatIsAccepted, TestDiscardBehindBothTunnels, TestDiscardBehindBothTunnelsThatIsSilent, TestWideDiscardNamesTheFirstTunnel, TestWideDiscardInBothDirections, TestDiscardBetweenBranchesWithTwoTunnels, TestDiscardForANetworkNamedAsTwoHalves, TestOneWarningForOneDiscard, TestDiscardsOfALargeHubAreJudgedInTime, TestLateDiscardIsSentBeforeEachTunnel -->
<!-- test: internal/component/ike/engine/tunnel_hold_undo_test.go TestRefusedCommitKeepsTheRunningHolds, TestHeadOfficeWarningTellsWhatIsSafe, TestWaysOutRankBeforeTheFirstPeer, TestSessionCheckReadsThePorts -->
<!-- test: internal/component/ike/engine/tunnel_hold_integration_linux_test.go TestHoldStopsWhatAnotherTunnelDelivers, TestHoldLetsARoutedTunnelTakeOver -->
<!-- test: internal/component/ike/engine/tunnel_hold_carry_integration_linux_test.go TestBackupTunnelCarriesTheTrafficOfATunnelThatIsDown, TestHeadOfficeTakesWhatASpokeSendsToTheLAN, TestICMPErrorFromOneTunnelMeetsTheHoldOfAnother -->
<!-- test: internal/component/ike/engine/tunnel_hold_outside_integration_linux_test.go TestTunnelThatTheFarEndNarrowed, TestRekeyLetsNoPacketOutInTheClear, TestUnnamedTunnelThatIsUp -->
<!-- test: internal/component/ike/engine/tunnel_hold_route_based_integration_linux_test.go TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown -->

### Transit traffic

An operator entry decides the traffic Ze forwards between a protected host and the
outside, as well as the traffic Ze sends and receives. RFC 4301 Section 6:
"Disposition of non-error, ICMP messages (that are not addressed to the IPsec
implementation itself) MUST be explicitly accounted for using SPD entries."
Linux checks a forwarded packet in FWD and then in OUT (`ip_forward` calls
`xfrm4_policy_check` for `XFRM_POLICY_FWD`, then `xfrm4_route_forward`), never in
IN, so out and in policies alone decide no forwarded packet in the remote-to-local
orientation. On a backend whose `RequiresForwardPolicy` answers true,
`spdEntryPolicies` therefore hands the dataplane the entry's out and in halves
(`spdPolicyParams`) and then its transit projection (`spdTransitPolicies`):

| Entry direction | Decision, at the entry's order | Gate, at `PriorityTransitGate` |
|---|---|---|
| `in`: remote to local | the in half's selectors in FWD, with the entry's action | a bypass only: the same selectors in OUT |
| `out`: local to remote | none: the out half already decides in OUT | a bypass only: the out half's selectors in FWD |
| `both` | the `in` row | both rows |

A gate is a template-free allow two ranks above the catch-all, beneath every
Child SA policy, every operator order and every hold, so an `in` or `both` bypass
does not pass forwarded traffic that a hold names: that takes `direction out`. A
gate that only overlaps a
PROTECT policy or another entry's decision never takes a packet from it. Rank
does not keep apart two policies with one kernel identity (selector, direction
and if_id): Linux replaces the policy it holds with the one installed second,
whatever the priorities (`xfrm_policy_insert_list`), so a decision or a
half on the selector of a peer's Child SA policy would replace it, a PROTECT
policy with an allow, and the peer's traffic would leave in clear. A gate there waits
in the ledger behind the peer's policy. Two refusals
keep the others out. The commit refuses an operator entry whose half or decision has
the selector of a tunnel policy, a hold or a forward entry of a configured policy-based
peer (`spdPeerSelectorRefusal`, above).
The XFRM ownership ledger refuses the install where the selector a peer
negotiated, narrower than it configured, is the same
(`dataplane.PolicyOwnedError`, "Policy ownership" below): a reload is then
refused, a start reports the entry through `ipsec-spd-install`, and both name
`delete vpn ipsec policy <name>` (`spdInstallRefusal`); a Child SA that arrives
on a selector an operator entry already holds is refused the same way and
reported by the Child SA install check. A gate only keeps the catch-all of
the other lookup (the OUT catch-all under `unmatched discard`, or the namespace
FWD default) from refusing what the decision admitted. The gates are the
operator counterparts of a Child SA's delivery and outbound forward entries
(`appendChildDeliveryPolicies`, `appendChildOutboundForwardPolicies`), ranked
behind those because an operator order may sit above every Child SA. A
projected policy that would carry the kernel identity of one already in the set
(selector, direction and if_id, never the priority) is left out, decisions before
gates, so an entry whose local and remote sides are equal keeps its decision at
its order. The projection has no owner record, like the halves (`ownedEntry`
names every template-free entry but a Child SA's as node-wide), and `show vpn ipsec dataplane policy` lists
each policy with its direction, the `operator` role and its priority. VPP gets no
forward entry, because its inbound SPD applies before routing.

Two shapes can get no projection, because a forward check that runs before
reassembly would read them wider than written:

- A bypass with a port, projected only on a kernel that gathers fragments. RFC
  4301 Section 7.4: "All implementations MUST support stateful fragment checking
  to accommodate BYPASS traffic for which a non-trivial port range is
  specified." Stock Linux classifies a forwarded non-initial fragment with port 0
  (`LL-XFRM-FRAGMENT-SELECTOR`). The stateful check is the kernel route of owner
  decision 1: on a kernel whose receipt carries capability bit 3, K3 reassembles
  every fragment at PRE_ROUTING while a port-scoped policy exists, so the FWD
  check reads the whole datagram's ports, and the entry gets its decision and
  gates like any other (`spdForwardGathers`,
  `TestPortScopedBypassForwardPathFollowsFragmentGathering`; the packet proof is
  the unmatched-discard half of
  `TestRFC4301ForwardedFragmentsRespectOperatorDisposition`, where a bypassed
  datagram's fragments cross and a lone tail or a datagram no entry names stays
  behind). On any other kernel no port-scoped bypass is stored in FWD
  (`TestPortScopedBypassNeverReachesTheForwardPath`), so forwarded traffic on its
  ports would keep the disposition of the next entry that matches it. A commit
  there refuses such an entry unless its local prefix is one address the host
  holds (Thomas, 2026-11-20, "refusal until done"; Decisions above), and a start
  installs it for Ze's own traffic, logs it at Error and reports it through the
  `ipsec-spd-forward-bypass` doctor check. A port-scoped discard is projected on
  every kernel, since it can only drop what another entry would admit; without
  bit 3 a forwarded non-initial fragment of its traffic, read with port 0, still
  escapes it to the next entry (AC-2 of the RFC 4301 architecture spec).
- An ICMP selector that holds type 0 code 0, which is what Linux reads from every
  fragment (`ICMPSelector.MatchesFragmentTypeCode`). The commit refuses such an
  `out` or `both` entry (`validateICMPFragments`); an `in` entry is accepted for
  traffic to Ze and decides no forwarded traffic.

Linux tells the orientation of a forwarded packet only by its addresses, so an
entry whose local and remote prefixes overlap also decides the overlapping part
of the other orientation.

A FWD gate can also match a forwarded ICMP error that arrived on a Child SA, by
the error's own headers, and so can the FWD decision of an `in` or `both`
bypass, which is a template-free allow at the operator's order. Stock
`__xfrm_policy_check` then never takes `xfrm_in_fwd_icmp`'s payload policy, and
it rejects a consistent error (`XfrmInTmplMismatch`), which RFC 4301 Section 5.2
step 4 forbids: the payload is what must match. Thomas decided on 2026-11-20
that the kernel repairs it. A new K1 capability bit 7, "forwarded ICMP error
past a gate", changes the FWD check: an ICMP error that arrived with a secpath,
and whose own-header policy is a template-free ALLOW carrying
`XFRM_POLICY_ICMP`, takes `xfrm_in_fwd_icmp`'s payload policy instead. The hunk
tests the policy's kind (FWD, no template, ALLOW, the flag) and never its
priority, so it serves a gate and a bypass decision alike. Ze sets
`XFRM_POLICY_ICMP` on every FWD policy an operator bypass projects, its FWD gate
and its FWD decision, and requires bit 7 as it requires bits 5 and 6. Two routes
were set aside: not projecting a bypass into a FWD gate where it would cover
Child SA traffic (it narrows what an operator entry decides), and a template on
the gate. The reason given then, that `xfrm_state_ok` needs an exact tunnel
destination, is wrong for Linux v7.4: it compares the source address of a template
alone, and only when the template has one (Facts above). The decision stands, and
the gates carry no template. The outbound forward entry of a Child SA does have one
(Decisions above), and not the flag, so the hunk never acts on it. The bit 7 hunk sits in `__xfrm_policy_check` just before
the stock `xfrm_in_fwd_icmp` call: a payload policy it finds replaces the
bypass, and an error whose payload selects no policy keeps the bypass's verdict.
The kernel reads the flag there on a FWD allow alone, so `spdTransitPolicies`
sets it on the FWD gate and the FWD decision of every bypass
(`SPParams.ICMPErrorPayload`, written as `XFRM_POLICY_ICMP` by
`xfrmPolicyFromParams`, which refuses it on an OUT policy, a discard and a
protect policy). A discard's FWD decision does not carry it, since the hunk acts
on an ALLOW only, and neither does the OUT gate of an `in` or `both` bypass, nor
any OUT half: on an OUT allow the flag is what `icmp_route_lookup`'s reversed
`XFRM_LOOKUP_ICMP` lookup accepts, and an error this node sends about traffic
the policy covers would then leave sourced from the address it quotes. The
readback reports the flag as `ICMPErrorPayload`, shown as `icmp-error-payload`.
<!-- source: deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch -- __xfrm_policy_check, XFRM_ZE_CAP_ICMP_FORWARD_GATE -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdTransitPolicies -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmPolicyFromParams, policyInfoFromKernel -->
<!-- source: internal/component/ike/dataplane/xfrm_state_scope_linux.go -- checkXFRMStateScopeCapabilities -->

The readback reads DISCARD from the kernel action rather than from an empty
template list. The kernel accepts a template beside a `block` policy and ignores
it, so a discard another daemon installed with one would otherwise be reported
as a protect entry: the operator would be told their traffic is encrypted while
it is being dropped. An allow whose templates are all optional reads as a bypass, with no
mode, endpoint or reqid, because a packet in the clear passes it. So the outbound
forward entry is listed as `bypass` (`asksForSA`).

<!-- source: internal/component/ike/dataplane/dataplane.go -- SPAction, isTemplateFree -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmPolicyAction, xfrmPolicyFromParams, policyInfoFromKernel -->
<!-- source: internal/component/ike/dataplane/forward_template_linux.go -- asksForSA -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppSPDAction -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdPolicyParams, spdEntryPolicies, spdTransitPolicies, spdEntryHasTransit, reconcileSPDPolicies, installSPDPoliciesAtStart, undoSPDInstall, spdInstallOrder -->
<!-- source: internal/component/ike/engine/spd_order.go -- spdOrderRefusals, spdJudgedPolicies, peerConfiguredPolicies, verifySPDOrder, warnSPDOrderAtStart -->
<!-- source: internal/component/ike/engine/spd_forward_bypass.go -- spdBypassHasPort, spdLocalIsHeldAddress, spdForwardBypassRefusals -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- PriorityTransitGate -->
<!-- source: internal/component/ike/engine/doctor_spd_install.go -- answerSPDInstall, recordSPDReconcile -->
<!-- source: internal/component/ike/engine/unmatched.go -- unmatchedPolicies, installUnmatched -->
<!-- source: internal/component/ike/engine/apply.go -- applyConfig, releaseSPD -->
<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- xfrmInterfaceExemptions, interfaceSPDCatchAll, planXFRMInterfaceEntries -->

## Both ESP forms on one inbound state

RFC 7296 Section 2.23 says "all devices MUST be able to receive and process
both UDP-encapsulated ESP and non-UDP-encapsulated ESP packets at any time."
One XFRM state receives one form (`LL-XFRM-STATE-ONE-ESP-FORM` in
[Linux limitations](../linux-limitations.md#ll-xfrm-state-one-esp-form)).
`installChildDataplane` sets `SAParams.AcceptBothESPForms` on every inbound
Child SA state. For one that also carries the ESP-in-UDP template
(`UDPEncap`), `InstallSA` watches its SPI (`espFormReceiver.Watch`) with the
peer and local address and the template's ports in one call, so the first
datagram the receiver re-presents already carries the ports the state matches;
`RemoveSA` forgets it, and `MigrateTunnel` retargets it after a MOBIKE move. A
template-free state receives bare ESP itself and is never watched.

On a distribution kernel, a loaded `esp4_offload` module can consume bare ESP
in `esp4_gro_receive` before tc ingress and raw socket delivery. It calls
`xfrm_input` with the bare form, which an ESP-in-UDP state refuses, so neither
of Ze's receive paths sees that packet. The Linux-only runtime check
`ipsec-esp-form-offload` reads the receiver's state and, while it watches an
SPI, the shared `kernelcap.LoadedModules` snapshot. A loaded module is a
`doctor-ipsec-esp-form-offload` warning; an unreadable receiver or module list
is `doctor-ipsec-esp-form-offload-unknown`, never module absence. An idle
receiver reports neither. The check only reads and never unloads a module.

The loaded-module fix stops Ze, unloads the module, then starts Ze. The stop
removes Ze's Child SAs: `xfrm_set_type_offload` takes a module reference for an
ESP state even when that state requested no hardware offload, so unloading a
module while those SAs live can fail. Recreating Ze's SAs does not autoload the
module: `xfrm_state_construct` asks `xfrm_set_type_offload` to load it only for
`XFRMA_OFFLOAD_DEV`, which Ze's state serializer does not send. Another IPsec
owner can still hold or load it; the finding names that condition and the
existing per-interface `offload gro false` setting as the alternative when
that owner needs the module. A readable module list cannot detect ESP GRO
built into the kernel. That packaging is outside this loaded-module check's
proof; Ze's runtime kernel does not enable `CONFIG_INET_ESP_OFFLOAD`.
<!-- source: internal/component/ike/engine/register_esp_form_offload_linux.go -- init -->
<!-- source: internal/component/ike/engine/doctor_esp_form_offload_linux.go -- answerESPFormOffload, espFormOffloadModuleFindings -->
<!-- source: internal/component/kernelcap/modules_linux.go -- LoadedModules -->
<!-- source: internal/component/ike/engine/apply.go -- shutdown, stopAllPeers -->
<!-- source: internal/component/ike/engine/established.go -- cleanupChild -->
<!-- source: vendor/github.com/vishvananda/netlink/xfrm_state_linux.go -- xfrmStateAddOrUpdate -->
<!-- source: internal/component/iface/offload_linux.go -- applyOffloads -->
<!-- test: internal/component/ike/engine/doctor_esp_form_offload_linux_test.go TestDoctorESPFormOffloadLoadedModuleWarns -->
<!-- test: internal/component/ike/engine/doctor_esp_form_offload_linux_test.go TestDoctorESPFormOffloadUnreadableModulesWarns -->

The receiver names a watched SA by its SPI and its local address, the pair XFRM
keys an inbound state on (`__xfrm_state_lookup`). Ze draws each inbound SPI at
random and checks it against no SPI in use (`generateESPSPI`), so two Child SAs
on two local addresses can carry one SPI, and the kernel installs both. The
registry holds both, and the complete path looks a datagram up by its SPI and
its destination address, so each SA's bare ESP reaches its own target and a
datagram sent to an address no watched SA holds is dropped. `RemoveSA` forgets
only the SA on the state's destination, so removing an outbound SA whose
peer-chosen SPI equals a watched inbound SPI leaves the inbound SA served. The
fast path's map holds one target per SPI: it keeps the first SA watched, and the
program rewrites only a datagram from that SA's peer to its local address, so
the second SA's bare ESP takes the complete path, rate-bounded. While the fast
path is attached, Watch logs both local addresses at Warn under
`doctor-ipsec-esp-form-fast-path`, with `ze show vpn ipsec` as its fix and the
message saying that clearing either peer whose Child SA carries the SPI ends the
collision. A fast path that is unavailable or detached serves no SA, so the
collision costs nothing more there and Watch does not warn of it. When the
first SA is forgotten, the second takes the fast path over.

A MOBIKE move onto a local address another SA on the same SPI holds is refused
before the SAD is touched. `espFormRegistry.retarget` holds the one check of
that collision and answers why it refused (`errESPFormLocalTaken`, or
`errESPFormNotWatched` for an SA it does not watch). `MigrateTunnel` asks the
same check first, through `admitsMove`, and answers an operator error whose fix
is `ze show vpn ipsec`. A watch replaces an SA already on the same SPI and
local address rather than refusing it, so for an SA the receiver does not watch
yet this check is the only thing that keeps the move from taking another SA's
watch.

`MigrateTunnel` always templates the moved inbound state, so after the move the
kernel refuses its bare ESP and the receiver is the only server of that form.
For an SA the receiver does not watch yet, `MigrateTunnel` therefore opens the
receiver's paths, the raw ESP socket and the `ze-espform` device, and holds
them (`espFormReceiver.acquire`) before it touches the SAD. When they cannot
open, the move is refused with nothing changed: no state moves, the registry is
untouched, and the tunnel stays on its old address. The refusal is an operator
error (`xfrmMigrationUnserved`) that names the SPI and both local addresses and
wraps the cause, and its fix is the cause's own. The cause renders as its
problem and its own cause, never its fix line (`espFormRefusalCause`), so the
refusal shows one fix. Every open failure the host can produce is an operator
error with its fix (`openESPFormPaths`): the raw socket's open and its policy
exemption answer the capability install for EPERM (`espFormSocketRefusal`,
`espFormBypassRefusal`), the journal's SELinux and AppArmor denials for EACCES,
which a security module gives and no capability changes
(`espFormSecurityModuleRefusal`), the unit install that sets `LimitNOFILE` for
EMFILE, the `fs.file-max` write for ENFILE, `free -m` for ENOMEM and ENOBUFS, and
the receiver's warnings for any other answer, which Ze retries by itself
(`espFormOpenFailure`). The TUN open names its fix, and each later step of the
device's configuration answers the capability install for EPERM and the
receiver's warnings otherwise, because the name is Ze's after TUNSETIFF and the
device is gone again (`espFormTUNStepRefusal`). A sysctl write that fails for a
reason other than a read-only `/proc/sys` answers the `sysctl -w` of
`net.ipv4.conf.default` (`espFormTUNSysctlWriteRefusal`). A cause that is no operator
error is a Ze defect, such as a receiver the backend was built without, and
passes through with the move's context and no fix line. This is the same
refusal class `InstallSA` gives an SA whose bare form nothing would serve: it
wraps the same operator error, whose fix the engine reads
(`childInstallRefusedFix`).

The receiver records its last failure to open its paths, the error and its
time, under its lock, and clears the record on the next open that succeeds.
`ESPFormFastPathState.CompletePathFailure` carries it to the doctor, which reads
it and opens nothing: one `doctor-ipsec-esp-form-tun` error naming the cause
and saying that no Child SA that must receive both forms can be installed, or
moved onto the ESP-in-UDP form, until the path opens
(`espFormCompletePathFindings`). Only such a move acquires the paths: a watched
SA's move retargets the registry and opens nothing. It is the TUN code and not
the fast path's because its subject is the complete path, the socket and the
device the TUN finding names, and its consequence is that finding's, a refused
SA, which no fast path finding has. When the TUN record of the last apply has
the same cause, the check reports the receiver's finding alone
(`espFormDeviceFindings`, `espFormSameCause`). The apply's TUN record also
controls device-finding applicability: removing every configured peer clears
that record and silences both device findings, while the receiver keeps its
last failure until an open succeeds. A configured peer with no running session
or Child SA still reports that failure. Every doctor finding calls the
complete path Ze's own receiver for bare ESP, including the fast-path findings
that explain the rate bound and the input interface the firewall sees.

A reader whose socket fails ends while the SAs it served stay in the SAD, so
its bare form is owed and unserved. Each reader has one revive worker
(`espFormReceiver.revive`), started with it, which wakes on that failure, logs
it at Warn under `doctor-ipsec-esp-form-reader-stopped`, hands it to the sink
the engine registered (`RegisterESPFormReaderStopped`, `reportReaderStopped`),
and opens the paths again until an open succeeds or the paths are stopped. The
stop is transient, and the first reopen often succeeds, leaving no record for a
check to read, so the engine raises it on the report bus as an error event under
that code, a registered event code, through its own `report-issue` request
(`espFormReaderStoppedSink`): the dataplane itself holds no route to the
daemon's bus. The wait before each attempt
is the receiver's, not one reader's (`reopenWait`): it doubles from one second
up to `ESPFormCompletePathReopenMax` (30 seconds) at each attempt and returns to
zero only at the stop of a reader that served `espFormReopenResetAfter` (a
minute) (`reopenWaitLocked`, `reviveLocked`), so a socket that fails right after
each open is not reopened in a tight loop. After `Close`, a Watch or acquire
refuses with `errESPFormReceiverClosed` and opens nothing. A Watch or acquire that meets the
stopped reader first (`servingLocked`) opens the paths itself
(`reopenReaderLocked`), which closes the failed socket and the device before it
opens new ones, because two `ze-espform` devices cannot exist; when that open
fails, it refuses with the open's error and the revive worker keeps trying. The
reader takes no receiver lock. After the socket read ends, it takes only its
reader-life mutex while it checks retirement and publishes a failure. Its
socket's close can therefore join it under the receiver's lock
(`closeReaderLocked`). A revive worker takes the receiver's lock for each
attempt, so `Close` joins the workers after it released that lock.
A recorded failure is reported exactly once, even if replacement retires its
reader before the worker reports it. Intentional retirement before failure
publication produces no event. A retired worker cannot reopen its paths or
reset the replacement reader's backoff.
<!-- source: internal/component/ike/dataplane/espform_open_linux.go -- read, revive -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- retireLocked, closeReaderLocked, Close -->
<!-- test: internal/component/ike/dataplane/espform_reader_event_linux_test.go TestESPFormReceiverReportsFailureRetiredBeforeRevive, TestESPFormReceiverIntentionalRetirementHasNoFailureEvent, TestESPFormReceiverRetiredLifeCannotReopen, TestESPFormReceiverMatureRetiredLifeKeepsBackoff -->
<!-- test: internal/component/ike/dataplane/espform_reader_publication_linux_test.go TestESPFormReceiverConcurrentFailureAndRetirementReportsEveryRecordedFailure -->

The revive worker can raise its event while the plugin sends another RPC.
`sdk.Plugin.RaiseIssue` builds a request local to the call; the pipe path
multiplexes each request separately and serializes its framed write, and the
direct bridge admits concurrent dispatches. The daemon serializes the report
rate check and the error ring's append.
<!-- source: pkg/plugin/sdk/report.go -- RaiseIssue, reportCall -->
<!-- source: pkg/plugin/sdk/sdk.go -- callEngineRaw -->
<!-- source: pkg/plugin/rpc/mux.go -- CallRPC -->
<!-- source: pkg/plugin/rpc/conn.go -- writeFrame -->
<!-- source: pkg/plugin/rpc/bridge.go -- DispatchRPC, beginDispatch -->
<!-- source: internal/component/plugin/server/dispatch_report.go -- opReportIssue, admit -->
<!-- source: internal/core/report/report.go -- raiseError -->

The receiver's registry follows the SAD and never leads it: `MigrateTunnel`
moves the states first, while the receiver keeps re-presenting bare ESP on the
old address where the kernel still holds the SA, and only then retargets a
watched SA, or registers an SA that was not watched on its new address on the
paths it holds (`espFormReceiver.watchHeld`), which cannot fail. A failed move
that rolls back has left the registry unchanged and ends the hold
(`espFormReceiver.release`), which closes the paths when nothing else is
watched. A rollback that is lost (`ErrTunnelMigrationLost`) also forgets a
watched SA on its old address, because the caller retires that Child SA. A
retarget that fails after a move that succeeded costs serving only: the SA
still receives the ESP-in-UDP form, so Ze keeps the move, never rolls the SAD
back for it, and logs one Warn, from `followMove` alone, whose fix is
`ze show vpn ipsec`, the message naming `ze clear vpn ipsec sa peer <name>`
to install a new Child SA.

<!-- source: internal/component/ike/dataplane/espform.go -- espFormRegistry, watch, forget, target, watching, fastTarget -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver.Watch, espFormReceiver.acquire, espFormReceiver.watchHeld, espFormReceiver.release, espFormReceiver.Forget, espFormReceiver.retarget, espFormReceiver.admitsMove, syncFastPath, servingLocked, reopenReaderLocked, closeReaderLocked, espFormRegistry.empty, espFormRegistry.retarget, espFormRegistry.admitsMove, moveSlotLocked, run -->
<!-- source: internal/component/ike/dataplane/espform_open_linux.go -- openESPFormPaths, espFormSocketRefusal, espFormBypassRefusal, espFormSecurityModuleRefusal, espFormOpenFailure, espFormReceiver.read, espFormReceiver.revive, reportReaderStopped, reopenWaitLocked, reviveLocked -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNStepRefusal, espFormTUNSysctlWriteRefusal -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- ESPFormReaderStopped, RegisterESPFormReaderStopped -->
<!-- source: internal/component/ike/engine/register_esp_form_reader.go -- espFormReaderStoppedSink -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormDeviceFindings, espFormSameCause -->
<!-- test: internal/component/ike/engine/doctor_esp_form_peer_removal_test.go TestDoctorESPFormPeerRemovalHidesRetainedFailure -->
<!-- source: internal/component/ike/dataplane/xfrm_migrate_linux.go -- MigrateTunnel, xfrmMigrationCollision, xfrmMigrationUnserved, espFormRefusalCause, followMove -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormCompletePathFindings -->
<!-- test: internal/component/ike/dataplane/xfrm_migrate_linux_test.go TestXFRMMigrationUnwatchedSAOpensThePathsBeforeTheMove -->
<!-- test: internal/component/ike/dataplane/espform_refusal_linux_test.go TestXFRMMigrationUnservedRendersTheFixOnce -->
<!-- test: internal/component/ike/dataplane/espform_reopen_linux_test.go TestESPFormReceiverWatchReopensAStoppedReader -->
<!-- source: internal/component/ike/engine/child.go -- generateESPSPI -->
<!-- test: internal/component/ike/dataplane/espform_test.go TestESPFormRegistryHoldsTwoSAsOnOneSPI -->
<!-- test: internal/component/ike/dataplane/espform_run_linux_test.go TestESPFormRunServesTwoSAsOnOneSPI -->
<!-- test: internal/component/ike/dataplane/espform_linux_test.go TestESPFormRegistryRetargetRefusesATakenAddress -->
<!-- test: internal/component/ike/dataplane/espform_linux_test.go TestESPFormReceiverWarnsOfNoSharedSPIWhileUnavailable -->
<!-- test: internal/component/ike/dataplane/espform_fastpath_integration_linux_test.go TestESPFormFastPathSecondSATakesOver -->
<!-- test: internal/component/ike/dataplane/espform_fastpath_integration_linux_test.go TestESPFormFastPathWarnsOfASharedSPIWhileAttached -->
<!-- test: internal/component/ike/dataplane/xfrm_migrate_linux_test.go TestXFRMMigrationReceiverFollowsTheMove -->
<!-- test: internal/component/ike/dataplane/xfrm_migrate_linux_test.go TestXFRMMigrationRetargetRefusesAnotherSAsAddress -->

The receiver's state records each such SA for the doctor check
(`ESPFormFastPathState.SharedSPIs`, read from the registry by
`espFormRegistry.shared`): one entry per SA the fast path does not serve,
naming the SPI, the local address of the SA the fast path serves and the local
address of the one it does not. The entry appears with the second Watch and
goes with the Forget of either SA. While the fast path is attached, the check
reports each entry as a `doctor-ipsec-esp-form-fast-path` warning. It names the
SPI and both addresses, and says that the SA on the second address takes the
complete path at its rate bound because two Child SAs on different local
addresses drew the same random SPI. Its fix is
`ze clear vpn ipsec sa peer <name>`, for the peer whose current or pending
Child SA carries that SPI to the unserved address. The lookup compares the SPI
and the address while it holds the session's lock, the one a MOBIKE move
rewrites the address under. It does not read the Child SA a rekey replaced
(`supersededChild`), which only the session's own loop may read. Ze has no
command that rekeys one Child SA, so clearing that peer is how the SA draws a
new SPI, and that peer's tunnel carries no traffic until its new IKE SA and
Child SA are up. When no current or pending Child SA matches, as while a rekey
replaces it, or when the peer's name cannot be typed as one command word, the
fix is `ze show vpn ipsec`. That listing shows each peer's inbound SPI but
no local address, so the message says that clearing either peer whose Child SA
carries the SPI ends the collision: the cleared peer's new Child SA draws a new
SPI, and the other SA takes the fast path over. While the fast path is unavailable or
detached, every SA's bare ESP takes the complete path, so that status's own
warning is reported alone.

<!-- source: internal/component/ike/dataplane/espform.go -- espFormRegistry.shared -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver.fastPathState -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFastPathAttached, espFormSharedSPI, espFormSharedSPIPeer, espFormChildCarries -->
<!-- source: internal/component/ike/cmd/ipsec.go -- handleClearIPsecSAPeer -->
<!-- test: internal/component/ike/dataplane/espform_test.go TestESPFormRegistryListsSharedSPIs -->
<!-- test: internal/component/ike/dataplane/espform_linux_test.go TestESPFormReceiverReportsSharedSPI -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestDoctorESPFormSharedSPI -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestDoctorESPFormSharedSPIPeerRacesNoMOBIKEMove -->

Bare ESP for a watched SPI reaches XFRM in the template's form through one of
two paths, and both are policy-checked. Both serve an IPv4 outer header, and
for IPv4 the receiving device decides the check: the decapsulated packet keeps
that device as `skb->dev`, the input path and the input route set
`IPSKB_NOPOLICY` only when its `disable_policy` (ORed with `conf/all`) is 1,
and both devices carry 0 (the real link unless the operator set it, and
`ze-espform` always), so the inbound policy check matches the packet against
the SA's selectors (RFC 4301 Section 5.2). IPv6 decides the check differently,
from the `DST_NOPOLICY` flag of the local route rather than the device, and no
IPv6 SPI is watched yet (see the end of this section).

<!-- source: internal/component/ike/engine/child.go -- installChildDataplane, inbound.AcceptBothESPForms -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- InstallSA, RemoveSA -->
<!-- source: internal/component/ike/dataplane/xfrm_migrate_linux.go -- MigrateTunnel -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver.Watch, espFormReceiver.Forget, espFormReceiver.retarget -->
<!-- source: internal/component/ike/dataplane/espform.go -- espFormRegistry -->

**The fast path** is a tc ingress program built from `asm.Instructions`
(`espFormFastPathSpec`), one variant for an Ethernet link (14 octets of L2
header) and one for an L3 device. Before it reads the packet it reads a
one-element gate map (`ze_esp_gate`), and while the gate holds 0, or cannot be
read, it leaves every packet untouched with `TCX_NEXT`. A new collection's gate
reads 0. It looks the SPI up in a hash map
(`ze_esp_watch4`, `ze_esp_watch6`), checks the outer source and destination
against the target, inserts the eight-octet UDP header with
`bpf_skb_adjust_room(BPF_ADJ_ROOM_NET)`, writes the template's ports, and fixes
the lengths, the protocol and the IPv4 header checksum. It verifies the
received IPv4 header checksum first, so it never gives a corrupt header a valid
one. An IPv6 datagram gets checksum `0xffff` and is marked
`CHECKSUM_UNNECESSARY` with `bpf_csum_level`; that UDP receive then skips the
checksum is unproven, and nothing reaches the IPv6 half until
`plan/post-release/features/spec-ike-ipv6-transport.md`, which owes that proof.
The IPv6 datagrams it skips are served by no other path either: the complete
path reads IPv4 only. Every datagram it does not
rewrite leaves byte-identical with `TCX_NEXT`: a fragment, an IPv4 header with
options, an IPv6 extension header, a `CHECKSUM_COMPLETE` IPv6 skb, an IPv4
header whose checksum is wrong, and a datagram the helper refuses (a GSO skb).
A rewritten datagram also answers `TCX_NEXT`, so a program attached behind it
(the trafficusage counter) still runs. Only a datagram whose room was opened
and whose header write then failed is dropped. A per-CPU counter
(`ze_esp_count`) counts the rewrites per family.

<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathSpec, espFormFastPathInstructions, espFormFastPathIPv4, espFormFastPathIPv6 -->

Ze attaches the program at the head of every non-loopback link while any SPI
is watched, follows links created later through a netlink link subscription,
and logs a link type the program has no variant for by name. `lo` and
`ze-espform` stay unattached. Every watch, forget and retarget also writes the
map. The last forget and `Close` detach every link and release the map.
The receiver starts the fast path after the complete path, and the fast path
never refuses an SA: when the program cannot load, or a map write fails, the
failure is logged at Warn with its doctor code and the complete path serves
the SPI. Each watch, forget and retarget updates the registry and decides the
start or stop under one lock, so a watch that races the last forget never finds
the receiver stopping under it. `ESPFormFastPathState` on the XFRM backend reports the fast path's state for
the doctor check. While no Child SA on UDP port 4500 is installed the receiver
is idle and has not tried to load the program yet, so every configuration apply
that configures a peer probes readiness once (`recordESPFormFastPath`, calling
`dataplane.ESPFormFastPathReady`, which runs `loadESPFormFastPathCollection`,
probes TCX at an unused ifindex, and closes the collection) and stores the
outcome (`espFormFastPathRecord`) for the idle branch of the runtime doctor
check. A capability refusal (`EPERM`) is worded through
`privilege.CapabilityRemedy("CAP_BPF", "CAP_NET_ADMIN")`, a kernel without TCX
(`ebpf.ErrNotSupported`) points to `RuntimeKernelBuildFix`, and any other
failure is reported as undetermined so Ze never claims readiness it did not
measure.

<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- the fast path's attach lifecycle -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_probe_linux.go -- ESPFormFastPathReady, espFormFastPathFaultOf -->
<!-- source: internal/component/ike/engine/apply.go -- recordESPFormFastPath -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- newESPFormFastPathRecord, espFormFastPathReadinessFindings -->
<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver.Watch, espFormReceiver.Forget, espFormReceiver.watchFastPath, openLocked, stopLocked -->
<!-- source: internal/component/ike/dataplane/espform_backend_linux.go -- ESPFormFastPathState -->

**The complete path** is the raw `IPPROTO_ESP` reader (`espFormReceiver.run`).
Linux delivers a copy of every bare ESP datagram to a raw socket before XFRM
refuses it, reassembled when it was fragmented. A datagram the fast path
rewrote is UDP by then, so the reader never sees it and no datagram is served
twice. For a watched SPI whose source is the SA's peer, the reader builds the
ESP-in-UDP datagram (`writeESPForm`, IPv4 header checksum computed) and writes
it into the TUN `ze-espform` (`espFormTUN.inject`). Ze writes
`disable_policy` 0 and IPv4 `rp_filter` 2 on the TUN: the datagram keeps the
peer's source, whose route leaves through the real link, so strict reverse-path
filtering (1) would drop it. Where `/proc/sys` is read-only and Ze cannot
write, it requires the TUN's own `disable_policy` to be 0 already, and it
accepts the `rp_filter` the kernel applies (the larger of `conf/all` and the
device's value) when that value is not 1, because only strict filtering drops
the datagram (`settleESPFormTUNUnwritable`). An operator who sets
`conf/all/disable_policy` 1 disables the check on every device, this one
included. The path runs in userspace, so `espFormLimiter` bounds it to 5000
datagrams per second with a burst of 10000. The reader socket and the TUN open
on the first watch and close on the last forget, and the TUN is not persistent,
so a daemon that dies leaves no device behind.

<!-- source: internal/component/ike/dataplane/espform_linux.go -- espFormReceiver.run, openLocked, stopLocked -->
<!-- source: internal/component/ike/dataplane/espform_open_linux.go -- openESPFormPaths -->
<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUN, openESPFormTUN, espFormTUNSysctls, settleESPFormTUNUnwritable -->
<!-- source: internal/component/ike/dataplane/espform.go -- writeESPForm, espFormRate, espFormBurst -->

A firewall rule keyed on the input interface sees `ze-espform` for the traffic
the complete path carries. The fast path runs at tc ingress, which
`__netif_receive_skb_core` (`net/core/dev.c`, v7.0) runs in
`sch_handle_ingress` before `nf_ingress`, the netdev ingress hook, and both run
before `ip_rcv` reaches `NF_INET_PRE_ROUTING` (`net/ipv4/ip_input.c`). A
datagram the fast path rewrites therefore reaches every netfilter hook as UDP
to port 4500, and a rule on `protocol esp` would never see it. A datagram the
complete path carries passes `NF_INET_LOCAL_IN` as ESP first, because
`raw_local_deliver` hands the reader its copy after that hook
(`ip_local_deliver`), so a rule there still applies to it; the datagram Ze
writes into `ze-espform` then passes the hooks again as UDP to port 4500.

So the fast path rewrites only while no nftables rule on the input path can
drop or change ESP. The fast path's worker reads the kernel's ruleset, not Ze's own
copy, because that copy holds no table another program loaded, and judges it
(`espFormFirewallBlocks`): the base chains of the ingress, prerouting and input
hooks of every table in the inet, ip, netdev and bridge families, each walked
rule by rule. It opens the gate only when every such chain is safe. It judges
the ruleset when the fast path starts and again on each commit an nftables
watch signals. Each judgment dumps the ruleset holding no lock, and
publishes only when no hold, release or commit came while it read. One
judgment is several dumps (the tables, the chains, then one rule dump per base
chain), and `NLM_F_DUMP_INTR` flags a commit inside one dump only, while the
watch's `NFT_MSG_NEWGEN` can arrive after the last dump ended. So the
judgment reads the ruleset's generation (`NFT_MSG_GETGEN`) before its first
dump and after its last. Every commit bumps that counter. When the two reads
differ, a commit landed between two dumps, and the judgment publishes nothing
and runs again (`errESPFormRulesetChanged`).

The bracket catches a commit that starts and ends inside one judgment without
waiting for the watch, but it does not refuse every splice. `nf_tables_commit`
(v7.0) stores the bumped counter (`smp_store_release(&net->nft.base_seq,
base_seq)`) before it flips the generation cursor that decides which rules are
active, and before its commit loop applies table and chain updates, chain
policy included; `NFT_MSG_GETGEN` is answered under RCU, not under the commit
mutex. A first read can therefore answer the new number while the dumps still
read the old state, and the two reads agree. The kernel sends `NFT_MSG_NEWGEN`
after that loop, so the watch signals every such commit once it applied, and
the signal closes the gap.

Every change of the ruleset the worker sees, a commit the watch signals or a
bracket that moved, shuts the gate before the judgment that follows, as a hold
does (`firewallCommitted`). The gate is therefore open only over a ruleset some
judgment published, never across a change the watch delivered, and a judgment
that a commit spliced is open for at most the watch's latency, the same window
as a commit that lands while the gate is open. When two passes in a row each
see the ruleset move, the commits are a stream (fail2ban adding a set element
every few milliseconds is one, each element a commit): the worker keeps the
gate shut and judges again after a wait that starts at
`espFormNFTRejudgeFirst` (50 ms) and doubles to `espFormNFTRejudgeMax` (1 s),
so it never dumps back to back. The wait runs in the worker's loop, which
still applies link updates and ends at stop; a commit during it shuts the gate
again and leaves the judgment to the wait. A dump message the kernel flagged
`NLM_F_DUMP_INTR` (`errESPFormDumpInterrupted`) counts as a move of the ruleset
exactly as a moved generation does (`espFormRulesetMoved`): it shuts the gate
and steps the epoch, and never publishes `dump-failed`. From the first judgment
of a stream that ends Moving, the state reports the `moving` reading with
`FirewallMovingSince`, the worker clock's time when that judgment ended
(`firewallMoving`): the commits it met came before it, so the ruleset has kept
changing since at least then. The reading lasts until a judgment publishes or a shut records its own reading.

<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- judgeFirewall, espFormRulesetMoved, firewallCommitted, judgeWatched, firewallMoving, endMovingLocked, espFormNFTRejudgeFirst, espFormNFTRejudgeMax -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- serve -->

A ruleset
that cannot be read, a watch that ended, and a rule that can drop ESP each
shut the gate. `ESPFormFastPathState` then reports `FirewallBlocked` with the
first such rule in `FirewallSite`, or the failure in `FirewallCause`. With the
gate shut, the complete path serves the SA's bare ESP after the firewall
decided on it, rate-bounded.

`FirewallReading` (`ESPFormFirewallReading`) says how the ruleset is read, so a
reader never matches the cause's text: `unheld` while no program is loaded,
`pending` until the first judgment publishes, `read` once one read the ruleset
(`FirewallBlocked` then says whether a rule can drop ESP), `unreadable` when the
reader or the watch could not open at start, `rewatching` while the worker
opens a failed watch again, `watch-closed` when `Close` ended the watch,
`dump-failed` when the reader and the watch are open but the last dump failed,
and `moving` while a stream of commits keeps every judgment from reading the
ruleset (`FirewallMovingSince` is when the first judgment that met the stream
ended, not when the stream began, so the ruleset has kept changing since at
least then; `FirewallBlocked` and the fields beside it are clear). While the
fast path is attached, the doctor check chooses its finding and its fix from
the reading alone, under `doctor-ipsec-esp-form-firewall`. While it is
unavailable (the program never loaded) or detached (it loaded, then a write
that shuts the gate failed, `detachLocked`), no program reads the gate, so the
doctor reports that status alone and no firewall finding. The two have their
own findings under `doctor-ipsec-esp-form-fast-path`: unavailable names
`CAP_BPF`, the unit and the kernel, with the unit and capability install as its
fix; detached says the gate could not be shut, so the program was detached from
every link and bare ESP takes the complete path, with `sudo systemctl restart ze`
as its fix, the command the dataplane's warning names. A link subscription that
ends after the detach leaves the detach as the cause (`followEnded`). Where a
firewall finding below says no restart is needed, it says so for the firewall
reading alone, because under `attached` it can sit beside the finding for a
link subscription that ended, whose fix is a restart:

<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- writeGateLocked, detachLocked -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- followEnded -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- ESPFormFastPathDetached -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFastPathFindings, espFormFastPathDetached, espFormFastPathUnavailable -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestDoctorESPFormFastPathDetached -->
<!-- test: internal/component/ike/dataplane/espform_fastpath_gate_linux_test.go TestESPFormFastPathFailedShutDetaches -->
<!-- test: internal/component/ike/dataplane/espform_fastpath_gate_linux_test.go TestESPFormFastPathSubscriptionEndKeepsTheDetachCause -->


| Reading | Finding | Fix line |
|---------|---------|----------|
| `unheld`, `pending` | none | |
| `read` | the blocking site, when `FirewallBlocked`; none otherwise | the command or editor lines chosen for the site's table, or the warning log when none was chosen (a Ze defect) |
| `unreadable`, `watch-closed` | nothing reads the ruleset again until ze restarts | `sudo systemctl restart ze` |
| `dump-failed` | no restart is needed: the watch still runs, so the next commit reads the ruleset again, and nothing reads it before then | `sudo systemctl restart ze`, which reads it at once |
| `rewatching` | no restart is needed: Ze watches again by itself, at most 30 seconds apart | `ze show log recent \| limit level warn \| limit component ike.dataplane`, which names why the watch keeps failing |
| `moving`, `FirewallMovingSince` ten seconds ago or longer | the ruleset has kept changing since at least the time it names, so bare ESP takes the complete path at its rate bound, at most 5000 datagrams per second; no restart is needed: the fast path comes back on once the commits pause long enough for one read, and that read finds no rule that can drop ESP; run the fix to see which tool keeps committing, then make that tool batch its changes, or stop it (fail2ban, for example) | `sudo nft monitor` |
| `moving`, `FirewallMovingSince` shorter than ten seconds ago | none: the fast path outlasts a burst of commits | |

<!-- source: internal/component/ike/dataplane/espform_state.go -- ESPFormFirewallReading, ESPFormFirewallMovingReportAfter, ESPFormFixMoving, ESPFormFixRestart, ESPFormFixLog -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFastPathFindings, espFormFirewallFindings, espFormFirewallDumpFailed, espFormFirewallRewatching, espFormFirewallUnread, espFormFirewallMoving -->
<!-- source: internal/component/ike/dataplane/espform.go -- espFormRate -->

Only a watch that `Close` ended keeps the gate shut until the fast path stops.
A watch that fails, on a failure the library reports or on a monitor that
ended with no `Close` asking for it, is opened again by the worker in the
namespace the fast path started in. The wait before each attempt doubles from
one second (`espFormNFTRewatchFirst`) to a cap of thirty seconds
(`espFormNFTRewatchMax`), and a watch that opens resets it. Once the new watch
is up, a fresh dump, which begins after it and so covers every commit made
while nothing watched, judges the ruleset again and reopens the gate when it
finds no rule that can drop ESP and no hold is open.

The watch's socket asks for a 16 MiB receive buffer
(`espFormNFTWatchBufferOctets`) through `SO_RCVBUFFORCE`, past
`net.core.rmem_max`. The kernel queues one notification for each object a
transaction changes before the `NFT_MSG_NEWGEN` that ends it, and Ze's firewall
applies its whole ruleset on every apply, so a large commit could overflow the
default buffer, and the next receive then fails with `ENOBUFS` and ends the
watch. The larger buffer makes that overflow less likely; it does not rule it
out, and the reopening above recovers it. The option needs `CAP_NET_ADMIN`, as
joining the nftables group does: when the kernel refuses it, Ze logs a warning
and the watch keeps the kernel's default buffer, because the option never fails
the dial.

The watch has one known limit: a removal it is never told of. When the process
that owns a table created with the owner flag (`NFT_TABLE_F_OWNER`) exits, the
kernel removes the table outside any commit (`nft_rcv_nl_event`, then
`__nft_release_table`, `net/netfilter/nf_tables_api.c`, v7.0), with no
generation bump and no `NFT_MSG_NEWGEN`. A gate that table shut stays shut
until the next commit, by any program, has the worker judge again. That limits
the fast path's liveness, never the firewall's decision: an accept in one base
chain does not stop another, so removing a table can make no safe ruleset
unsafe.

<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- espFormNFTRewatchFirst, espFormRewatchIn, nextWait, watchLost, watchAgain, firewallWatchEnded, firewallWatched, firewallRewatchFailed, shutGateLocked, clearFirewallLocked -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- espFormNFTRewatchMax, ESPFormFirewallReading -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFirewallFindings -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- serve -->
<!-- source: internal/component/ike/dataplane/espform_firewall_kernel_linux.go -- espFormNFTWatchBufferOctets, startESPFormNFTWatch, espFormNFTWatchBuffer, forceESPFormNFTWatchBuffer, errESPFormNFTWatchEnded -->
<!-- test: internal/component/ike/dataplane/espform_firewall_linux_test.go TestESPFormNFTWatchReceiveBuffer -->

The walk is conservative, and it judges each rule from that rule's own
expressions, with no model of the registers (`espFormJudgeRule`). A rule is
excluded only when its first two expressions are a load and an equality compare
of exactly the register that load wrote, against one octet that is not ESP's
value (`espFormExcludesESP`). Three loads count, each a value the kernel computes
from the IPv4 header of the packet the program rewrites (`espFormFirstLoad`):
`meta l4proto` in every family walked, the IPv4 protocol octet (network header
offset 9, one octet) in an `inet` or `ip` table, and `meta nfproto` in an `inet`
or `ip` table, where it reads `ipv4` for every IPv4 packet. ESP's value is 50
for the first two and `NFPROTO_IPV4` for the third. So `meta l4proto udp`, `ip
protocol tcp` and the `meta nfproto ipv6` guard Ze's firewall lowering puts first
in an IPv6 address match each exclude a rule. Nothing else does: not `meta
l4proto != esp`, not the same pair later in the rule, and not a match on
anything else (an address, a port, an interface, `meta protocol`, `nfproto` in a
`netdev` or `bridge` table). `nft_do_chain` runs a rule's expressions in order
from the first, so a compare of the register the first expression has just
written reads that load and nothing an earlier rule or expression left behind.

The stock producers whose drops sit on the walked hooks put their protocol match
first for this reason. GTSM's listen-port term (`listenPortTerm`) opens with
`meta l4proto tcp` ahead of the source address, which in its `inet` table would
lower to `meta nfproto ipv4` first and exclude nothing for an IPv4 peer; the
source match keeps its own `nfproto` guard directly ahead of its address load
(`lowerAddrMatch`). The on-host DDoS drop (`buildDropTerm`) opens with the
vector's protocol ahead of the victim address, and keeps the fast path off only
for a vector whose protocol is ESP or has no canonical name, where the drop can
match ESP to the victim. The proofs judge what the kernel firewall backend committed to a
kernel from the producers' own builders, `gtsm.FilterTables` and
`local.MitigationTable` (the table `applyMitigation` installs), never rules
written by hand.

<!-- source: internal/component/gtsm/gtsm.go -- listenPortTerm, FilterTables -->
<!-- source: internal/plugins/ddos/local/match.go -- buildDropTerm -->
<!-- source: internal/plugins/ddos/local/responder.go -- MitigationTable, applyMitigation -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerAddrMatch, lowerProtoMatch -->
<!-- test: internal/component/ike/dataplane/espform_firewall_stock_linux_test.go TestESPFormFirewallStockGTSMKeepsTheFastPathOn -->
<!-- test: internal/component/ike/dataplane/espform_firewall_stock_linux_test.go TestESPFormFirewallStockDDoSNamedProtocolKeepsTheFastPathOn -->
<!-- test: internal/component/ike/dataplane/espform_firewall_stock_linux_test.go TestESPFormFirewallStockDDoSUnnamedProtocolClosesTheFastPath -->

The definite accept (`espFormAcceptsESP`) has the same opening: a protocol
load, a compare of that register for equality with 50, then at most a counter
and an accept, and nothing else. It accepts every ESP packet that reaches it and
ends the chain's walk as safe. Ze's lowering of a term that matches `protocol
esp` and accepts takes that shape, and so does nftables' `meta l4proto esp accept`.

Every other rule can match ESP. It lets the walk go on to the next rule only
when every expression in it is on a short closed list (`espFormHarmless`) and
its verdict is accept, break or continue (`espFormJudgeVerdict`). Each entry
writes nothing but a data register, and either selects or records the packet
somewhere outside it: a compare or a range, a counter, a log, a limit, a load
from `meta`, `ct`, the packet or an extension header (a destination register
and no source register), a bitwise, byteorder, `fib`, `rt`, `socket`, `hash`
or `numgen`, and constant data into a data register. For an IPv4 packet `fib`
and `socket` set no verdict but `NFT_BREAK`: the `NF_DROP` at the end of
`nft_fib_inet_eval` is reached only for a result `nft_fib_init` refuses. `hash`
and `numgen` write their register and nothing else, and have no map form.
Every other expression closes the fast path, and the site names its class:

| Expression | Reason |
|------------|--------|
| A `meta` or `ct` write (`meta mark set`, `ct mark set`), `notrack` | `meta or ct set` |
| A payload or extension header write, a DSCP set included, and an extension header with no register (the TCP option strip, which can drop) | `packet rewrite` |
| A set lookup for membership (`ip saddr @s`) | `set lookup` |
| A lookup with a data output (a map) | `map lookup` |
| A lookup whose output is the verdict (a verdict map) | `verdict map` |
| A set add or update (`dynset`) | `set update` |
| `dup` | `dup` |
| A reference to a stateful object, other than a synproxy (`espFormObjref`) | `object reference` and the object type |
| `quota`, `connlimit` | `expression off the harmless list` and the type |
| `reject`, `queue`, NAT, masquerade or redirect, `tproxy`, `synproxy` | `reject`, `queue`, `nat`, `tproxy`, `synproxy` |
| A netdev `fwd` | `forward` |
| An iptables compat expression (`xt`, which iptables-nft writes for an extension) | `xt compat` |
| An expression the walk does not name | `unknown expression` and the type |

A set lookup is not harmless, membership included: on a hit `nft_lookup_eval`
runs the matched element's own stateful expressions
(`nft_set_elem_update_expr`), which the rule does not carry and the walk never
reads, and a `connlimit` there can set `NF_DROP`. No stock Ze rule needs one on
the path: copp's set match sits behind its TCP guard, which excludes the rule
first, and the irr whitelist ends in a drop of its own. A mark write is not
harmless, because a mark can choose a route through an `fwmark` rule. A DSCP set is not either: `nft_payload_set_eval` writes the
checksum delta at the offset the rule chose (`csum_offset`, any value up to
`U8_MAX`), so a one-octet DSCP write can rewrite the TTL and the protocol too.
Only base chains are read. A rule that can match ESP and sends it anywhere but
an accept or a drop (a jump, a goto, a return, a verdict map) counts as unsafe,
and its target is never read. In
`nft_do_chain` (`net/netfilter/nf_tables_core.c`) a return in a base chain skips
every later rule and meets the policy, and a goto pushes nothing, so the end of
its target is a return from the chain that went to it. A walk that read on past
either would count a later ESP accept that the ESP which left never reaches. A
ruleset that sends ESP through a jump therefore keeps the fast path off until an
ESP accept comes ahead of the jump. Every other verdict (drop, queue, stolen,
repeat, stop, or a code the walk cannot read) counts as able to drop. A chain
whose policy is drop, reached with no accept of ESP, is unsafe too.

The reader (`espFormKernelReader`) dumps the tables, the chains and the rules
itself, on one netfilter socket, rather than through the vendored library's
readers: `Conn.GetRules` drops every expression the library cannot decode, so a
netdev `fwd` would read as a rule with no verdict, and `Conn.ListTables` and
`Conn.ListChains` pass on a message the kernel flagged `NLM_F_DUMP_INTR`. A
table, chain or rule message flagged `NLM_F_DUMP_INTR` (the ruleset changed
while it was read, so what was read is two rulesets spliced) fails the dump,
and the gate stays shut until the judgment the commit's `NFT_MSG_NEWGEN` asks
for. That flag misses a commit between two dumps, which the generation
bracket above refuses. The reader dials the kernel's nftables netlink socket from the namespace the fast
path started in, and the watch joins the nftables multicast group there.

<!-- source: internal/component/ike/dataplane/espform_firewall_linux.go -- espFormFirewallBlocks, errESPFormRulesetChanged, espFormFirewallWalk, espFormBaseChains, espFormBaseBlocks, espFormJudgeRule, espFormJudgeVerdict, espFormFirstLoad, espFormESPValue, espFormExcludesESP, espFormAcceptsESP, espFormHarmless, espFormLookup, espFormObjref, espFormUnsafe, espFormFirewallSite -->
<!-- source: internal/component/ike/dataplane/espform_firewall_kernel_linux.go -- espFormKernelReader, openESPFormNFTReader, Generation, espFormGenerationFromMessage, espFormDumpMessage, errESPFormDumpInterrupted, espFormRuleFromMessage, startESPFormNFTWatch, espFormNFTWatch -->

Socket creation and link attachment keep the calling thread pinned while they
check the captured namespace's device and inode against the current thread's
namespace. An identity read error fails the operation. A confirmed match avoids
`setns`, which needs `CAP_SYS_ADMIN` even when the namespace is unchanged.
A different namespace retains an explicit switch and its permission checks.
The check validates the captured descriptor before opening another handle, so a
closed descriptor cannot appear equal after its number is reused. A valid
namespace at descriptor zero remains explicit: the nftables opener duplicates
it to a nonzero descriptor when a switch is required, because the socket
library reserves zero for the current namespace. The duplicate is closed after
the lasting socket opens, including when opening fails.
<!-- source: internal/component/ike/dataplane/espform_netns_linux.go -- espFormNetNSCurrent -->
<!-- source: internal/component/ike/dataplane/espform_firewall_kernel_linux.go -- startESPFormNFTWatch, openESPFormNFTWatchConnection -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- start, follow -->

The program passes every skb that carries a VLAN tag, out of band
(`vlan_present`) or in the frame, untouched to the complete path
(`espFormFastPathInstructions`). `skb_vlan_untag` runs before TCX in
`__netif_receive_skb_core` (`net/core/dev.c`), so on a VLAN's parent link TCX and
the netdev hooks see one skb whose protocol is already the inner IPv4, and a rule
there can still match the tag (`nft_payload_copy_vlan`,
`net/netfilter/nft_payload.c`). A rewrite would hand that rule UDP where it
matches ESP. The VLAN device's own TCX and hooks run on the next round of the
receive loop, where the datagram arrives untagged.

<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathInstructions, espFormFastPathSkbVLANPresent -->
<!-- test: internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go TestRFC4301BareESPFirewallDropKeepsTheFastPathOff -->

What the walk cannot see, it cannot gate on. The cases below are the ones known
today. They are not a proof that nothing else on a host decides on ESP after
tc ingress: anything outside the nftables ruleset that matches the IP protocol
meets the same limit.

- Rules loaded with iptables-legacy sit in x_tables, which no nftables dump
  returns, so the fast path rewrites past them; iptables-nft rules are nftables
  rules and are judged.
- Rules loaded with ebtables-legacy sit in the bridge's own ebtables tables
  (`net/bridge/netfilter/ebtables.c`), which no nftables dump returns either;
  an nftables `bridge` table is judged, and ebtables-nft writes one.
- A `BPF_PROG_TYPE_NETFILTER` program attached through a
  `BPF_LINK_TYPE_NETFILTER` link (`include/uapi/linux/bpf.h`, the
  `netfilter` attach fields `pf`, `hooknum` and `priority`) runs on an IPv4 or
  IPv6 netfilter hook, `NF_INET_PRE_ROUTING` and `NF_INET_LOCAL_IN` among
  them. It is a netfilter hook entry, not an nftables chain, so no nftables
  dump returns it, and it sees the rewritten datagram as UDP to port 4500.
- A tc ingress program or filter another owner attached behind the fast path
  sees the rewritten datagram as UDP to port 4500, because the fast path
  attaches at `link.Head()` and answers `TCX_NEXT` (`espFormFastPathNext`), and
  classic tc filters run after every TCX program (`sch_handle_ingress`,
  `net/core/dev.c`).
- Policy routing keyed on the protocol sees the rewritten datagram as UDP.
  `ip_route_input_slow` (`net/ipv4/route.c`) and `__fib_validate_source`
  (`net/ipv4/fib_frontend.c`) fill `flowi4_proto` and the ports from
  `fib4_rules_early_flow_dissect` (`include/net/ip_fib.h`), which dissects the
  skb as it is after tc ingress, and only once a rule that needs it exists
  (`fib_rules_require_fldissect`, counted from `fib_rule_requires_fldissect`
  in `include/net/fib_rules.h`). `fib4_rule_match` (`net/ipv4/fib_rules.c`)
  compares `rule->ip_proto` with that field. The reverse-path check is reached
  first: `fib_validate_source` runs `__fib_validate_source` whenever
  `rp_filter` is on (the secpath exemption does not apply, because XFRM has
  not seen the datagram yet), its lookup goes to the peer's address, so the
  `local` rule at priority 0 finds nothing and the walk reaches later rules,
  and a lookup that fails under `rp_filter` 1 or 2 ends at `e_rpf`, a drop. An
  `ipproto esp` rule answering `prohibit`, `blackhole` or `unreachable` then
  drops bare ESP and passes the rewritten UDP. The forward lookup reaches such
  a rule only when the `local` rule no longer sits at priority 0, as the usual
  VRF setup arranges. An `fwmark` rule never meets the difference through
  nftables: a rule that can match ESP and sets a mark is a `meta` write, which
  keeps the fast path off (`espFormHarmless`). So only a routing rule written by
  hand that selects on `ipproto esp` reaches it, unread by the walk in the same
  way as an iptables-legacy rule. Ze installs no `ipproto` rule. On a router
  with no named network instance, Ze leaves the kernel's priority-0 `local`
  rule in place (`ensureMPLSSelector`) ahead of its own rules: the MPLS context
  rules at 1010 and 1011, the default-instance policy routing fwmark rules at
  10000..19999, and the IPsec source guard at `iprule.IPsecSourceGuardPriority`
  (30000). With a named network instance, Ze moves the `local` rule to
  `iprule.LocalPriorityWithInstance` (1001), placing only member policy routing
  fwmark rules (`iprule.MemberPolicyPriorities`, 100..999) and the `l3mdev`
  rule (`iprule.L3mdevPriority`, 1000) ahead of it, while MPLS, default-instance
  policies, and the IPsec source guard remain behind it. Because no Ze rule
  selects ESP by protocol, the fast path remains unaffected.
  <!-- source: internal/core/iprule/priorities.go -- LocalPriorityWithInstance, MemberPolicyPriorities, L3mdevPriority -->
  <!-- source: internal/component/iface/instance_place.go -- placeInterfaces -->

The guide's "Both ESP wire forms" gives the operator's fix for each.

<!-- source: internal/component/ike/dataplane/espform_fastpath_linux.go -- linkAdded, the link.Head() anchor -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathNext -->

Ze's own firewall commits take a hold (`ESPFormFirewallHolder`, implemented by
the XFRM backend): the hold writes 0 into the gate before the commit, and its
release asks for a judgment that begins after the commit. A hold taken while
the fast path is idle still counts, so a start during the commit stays shut.
A commit by another program is seen only after it landed: the window is the
watch's latency, plus the end of the one dump the worker may be running when
the signal arrives, after which the signal shuts the gate. A stream of commits
keeps the gate shut until a judgment reads the ruleset with nothing moving. A
datagram in that window is still decrypted and checked against the SA's
selectors; what it misses is the firewall's decision.

<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- judgeFirewall, publishFirewall, hold, releaseHold -->
<!-- source: internal/component/ike/dataplane/espform_firewall_hold.go -- ESPFormFirewallHolder -->
<!-- source: internal/component/ike/dataplane/espform_program_linux.go -- espFormFastPathInstructions, the gate lookup -->

The IKE engine takes that hold through a firewall commit observer
(`holdESPFormFastPathForCommit`, registered from `init()` with
`firewall.RegisterCommitObserver`). `firewall.ApplyAll` runs it inside its
reconcile lock just before the backend applies, and calls its release once the
apply returns, on success and on failure. The engine and every firewall commit
run in the daemon ([the engine runs inside the daemon
only](ipsec-7-ikev2-engine.md#the-engine-runs-inside-the-daemon-only)), so the
hold covers the commits of every table owner. With no engine running it holds
nothing, because no fast path runs: `dataplane.Get` answers nil, or an XFRM
backend OSPF loaded with no dual-form receiver. The doctor check
`ipsec-esp-form-fast-path` reports a shut gate of an attached fast path as
`doctor-ipsec-esp-form-firewall`: the first blocking site, or the cause when
the ruleset was not read or followed, the complete path's rate bound, the
drops above it, and the fix.

The fix depends on who writes the blocking site's table
(`espFormFirewallAccept`). A table whose name does not start with `ze_` is not
Ze's, and the fix is the `nft insert` of an ESP accept at the head of that base
chain (`espFormForeignTableAccept`), or the ruleset listing when the table or
chain name holds a quote or a control character. Ze rewrites a `ze_` table, so
an nft rule there does not last, and who writes it is the firewall registry's
to say, which the dataplane does not import: the engine registers
`espFormOwnedTableAccept` with `dataplane.RegisterESPFormOwnedTableAccept`
(`register_esp_form_table.go`). A table a producer reserved
(`firewall.TableControlOf`) is answered with the control the producer declared
when it reserved it: the plugin that writes it, what decides its rules, and the
command that shows that state. Any other `ze_` table is the firewall config's,
and the fix, chosen at each doctor read from the tables Ze last applied, is the
editor lines that add the `accept-esp` term to the chain (`accept-esp-2` and up
when the chain has an `accept-esp` that does anything but accept all ESP),
`insert` it before the chain's first term, and commit it. A `ze_` table or chain name the config
cannot hold gets the ruleset listing.

<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- espFormFirewallAccept, espFormForeignTableAccept, espFormNFTQuotable -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- ESPFormOwnedTableAccept, RegisterESPFormOwnedTableAccept, FirewallAcceptFix, FirewallAcceptHow -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormOwnedTableAccept, espFormConfigSite, espFormConfigName -->
<!-- source: internal/component/firewall/reservation.go -- TableControl, MustReserveTableNames, TableControlOf -->
<!-- test: internal/component/ike/engine/doctor_esp_form_fast_path_test.go TestESPFormOwnedTableAccept -->

<!-- source: internal/component/ike/engine/register_firewall_observer.go -- holdESPFormFastPathForCommit -->
<!-- source: internal/component/firewall/commit_observer.go -- CommitObserver, applyObserved -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFirewallFindings, espFormFirewallBlocked, espFormFirewallUnread -->
<!-- source: test/ipsec/ipsec-esp-form-fast-path-doctor.ci -- show doctor reaches the engine's runtime check -->
<!-- source: test/ipsec/ipsec-esp-form-doctor-peer-removal.ci -- the device finding follows the configured peers across a reload -->

The `lo` re-presentation that `ze-espform` replaced arrived with
`disable_policy` 1, which sets `IPSKB_NOPOLICY`, so `__xfrm_policy_check2`
returned before any policy was read.

Dual-form serving over an IPv6 outer header is a gap owed after the first
release. Ze has no IPv6 IKE transport yet: the IKE listener opens `udp4` only
(`transport/udp.go` `newTransport`) and the probe refuses an IPv6 peer
(`engine/probe.go`), so no Child SA with IPv6 outer addresses is negotiated.
`InstallSA` refuses one that asks for both forms, and `MigrateTunnel` refuses a
MOBIKE move to IPv6 endpoints. The IPv6 variant of the fast path program is
built and tested, and nothing writes its map. The work is owned by
`plan/post-release/features/spec-ike-ipv6-transport.md`.

<!-- source: internal/component/ike/dataplane/espform_tun_linux.go -- espFormTUNSysctls -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- InstallSA -->
<!-- source: internal/component/ike/dataplane/xfrm_migrate_linux.go -- validateXFRMMigration -->
<!-- source: internal/component/ike/transport/udp.go -- newTransport, the udp4 listener -->

On the VPP backend, policy-mode tunnel-mode inbound SAs satisfy
`SAParams.AcceptBothESPForms` natively without a separate re-presentation path:
both `UDPEncap: false` and `UDPEncap: true` installs decrypt bare ESP (IP
protocol 50) and RFC 3948 UDP-4500 encapsulated ESP (non-zero and zero IPv4 UDP
checksums) on one inbound SA, enforce one shared anti-replay window across wire
forms, and keep UDP-4500 IKE bypass intact. In VPP v26.06 policy-mode SPD
(`ipsec4_input_node` / `ipsec6_input_node` with Ze patch `0109`),
`ipsec_esp_packet_process` matches inbound tunnel PROTECT entries by
`(spi, da, sa)` without checking `IPSEC_SA_FLAG_UDP_ENCAP` and advances to
`esp0` before `esp4-decrypt` / `esp6-decrypt`, where tunnel-mode
`esp_decrypt_post_crypto` never reads `irt->udp_sz` (verified live on patched
`ze-vpp-deployment` at `e1b8e94eef` by `./le test deployment vpp scenario ipsec`).
Transport mode, where `esp_decrypt_post_crypto` reads fixed `irt->udp_sz`,
remains refused by `vppUnsupportedSA`.

<!-- source: internal/component/ike/dataplane/vpp.go -- vppBackend.InstallSA, vppUnsupportedSA -->
<!-- source: internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go -- TestVPPRealCleartextProbe -->
<!-- source: internal/le/test/deployment/vppevidencecleartext.go -- runCleartextProbe, vppDualFormProbeFrames, parseVPPSACounters, judgeTwoSACounters -->

## The application override guard

RFC 4301 Section 4.4.1 owes the administrator a choice over whether a user or
application may override the SPD. On Linux the override is a per-socket policy:
`xfrm_lookup_with_ifid` and `__xfrm_policy_check` consult `sk->sk_policy` before
any SPD entry, and `do_ip_setsockopt` and `do_ipv6_setsockopt` ask only for
`CAP_NET_ADMIN`. The kernel's own enforcement point is cgroup BPF on setsockopt:
`do_sock_setsockopt` runs `BPF_CGROUP_RUN_PROG_SETSOCKOPT` before the protocol
handler, and any attached program that answers 0 turns the call into `EPERM`.

`vpn ipsec application-override` (`deny` by default) selects it.
`applyApplicationOverride` (`engine/application_override.go`) attaches the guard
after the if_id 0 catch-all is first installed, moves
it on a reload, and `releaseApplicationOverride` detaches it after the catch-all
leaves. It goes also at an exit that leaves the rules (`leaveSPD`), because its link closes
with the process. So between two engines an application with `CAP_NET_ADMIN` can exempt its own
socket from the rules that stay. The next engine attaches its guard before it opens an IKE
socket. A guard that cannot attach under `deny` fails the apply, records its
refusal and cause-specific fix (`overrideGuardFaultOf` classifies the answer, and
`overrideGuardFix` answers
`privilege.CapabilityRemedy("CAP_BPF", "CAP_NET_ADMIN")` on `EPERM`, the
cgroup2 mount on `ErrNoCgroup2`, and `set vpn ipsec application-override allow`
otherwise; the commit refusal names the same cause and fix, no other cause's, and
`overrideGuardRefusalFix` adds setting `allow` as the way to accept the risk), and the
`ipsec-application-override` runtime doctor check
(`doctor_application_override.go`, declared in `engineDoctorChecks`) reports it
from the engine's own process. The seam is
`dataplane.OverrideGuard` (`override_guard.go`); the XFRM backend implements it
in `override_guard_linux.go`, VPP answers `OverrideGuardNotApplicable` because
its SPD holds no socket policies, and the noop backend answers `ErrNotSupported`.

The program (`overrideGuardInstructions`) is assembled in Go with
`cilium/ebpf/asm`, attached by link to the cgroup2 root found in
`/proc/self/mountinfo`, and lives as long as the link Ze holds: no bpffs pin. It
answers 1 for every option but `IP_XFRM_POLICY`, `IP_IPSEC_POLICY` (level
`SOL_IP`), `IPV6_XFRM_POLICY` and `IPV6_IPSEC_POLICY` (level `SOL_IPV6`), so
every other setsockopt on the host costs two loads and two compares. For those
four it answers 1 when `bpf_get_netns_cookie` says the socket is outside Ze's
network namespace, or when the caller is the process that loaded the guard, and
otherwise counts the refusal in a per-CPU array and answers 0.

The caller is named with `bpf_get_ns_current_pid_tgid`, handed the device and
inode of the loader's `/proc/self/ns/pid`, and compared with `os.Getpid`. Both
are then numbers in the same PID namespace. `bpf_get_current_pid_tgid` answers
in the initial namespace, which in a container (the interop lab, a Docker
deployment) never equals `os.Getpid`, so a guard built on it refused Ze's own
ESP form policy. A caller in any other PID namespace gets a non-zero answer from
the helper and is refused. The device is converted to the kernel's `dev_t`
encoding (`kernelDev`): `ns_match` compares against the nsfs superblock, and the
stat(2) encoding differs from it once the minor reaches 256. Both helpers are in
`bpf_base_func_proto` ahead of its `CAP_BPF` gate, and `cg_sockopt_func_proto`
falls through to it (`kernel/bpf/helpers.c`, `kernel/bpf/cgroup.c`, v7.3).

The socket policy of the ESP form reader, an inbound ALLOW
(`espFormBypassInboundPolicy`), lets the complete path read the bare ESP copy
that Ze's own inbound Child SA policy would refuse at `raw_rcv`. It covers that
read and nothing else: the datagram the reader writes into `ze-espform` gets the
inbound policy check (see "Both ESP forms on one inbound state"). The policy
carries `PriorityESPFormSocket` as a mark. The
kernel copies a socket policy's priority (`copy_from_user_policy`, reached from
`xfrm_compile_policy`) and never matches on it, so the read-back names that row
`esp-form-socket`. The IKE sockets (`ike-bypass`) and the OSPFv3 sockets that require
IPsec (`ospf`) carry marks of their own, and any other row is `socket-override`
(`socketPolicyRole`). A
process that set its policy before the guard attached can copy the mark; doctor
therefore counts every socket policy, not only the unmarked ones.

<!-- source: internal/component/ike/dataplane/override_guard_linux.go -- attach, overrideGuardInstructions, currentPIDNamespace, kernelDev, cgroup2RootFrom -->
<!-- source: internal/component/ike/dataplane/override_guard.go -- OverrideGuard, OverrideGuardStatus -->
<!-- source: internal/component/ike/engine/application_override.go -- applyApplicationOverride, releaseApplicationOverride -->
<!-- source: internal/component/ike/dataplane/policy_role.go -- socketPolicyRole -->

Both eBPF loads, the guard and the ESP form fast path, run in a daemon that is
not root and holds only the capabilities the systemd unit grants
(`privilege.DaemonCapabilities`). That set carries no `CAP_PERFMON`, so the
verifier judges both hand-assembled programs by its unprivileged rules, which
every other test here hides by loading as root. Linux 7.4 made one of them
stricter: it refuses a read of stack that only a helper has written, so both
programs zero a buffer before they hand it to one. Two guest-root tests prove each
load passes them: each starts this test binary again under uid 65534, with the
unit's set as its only effective capabilities, in a network namespace of its
own. `TestESPFormFastPathLoadsUnderTheUnitCapabilities` loads the fast path's
collection through `loadESPFormFastPathCollection` and attaches both programs at
the head of a dummy link's TCX ingress. `TestOverrideGuardLoadsUnderTheUnitCapabilities`
attaches the guard through `AttachOverrideGuard`, reads it attached, and
detaches it. The helper is the loader, so the guard exempts it, and the guard
governs only the helper's namespace.

<!-- source: internal/component/ike/dataplane/unit_capabilities_integration_linux_test.go -- TestESPFormFastPathLoadsUnderTheUnitCapabilities, TestOverrideGuardLoadsUnderTheUnitCapabilities -->

The nftables namespace tests use the same exact capability assertion in a
non-root subprocess. They open the real reader and watch in the current
namespace, check valid namespace descriptor zero, and require errors for a
different namespace and closed descriptors. The reader must observe a table
created in the helper's private namespace. These checks cover socket creation
that a successful program load alone does not exercise.
<!-- source: internal/component/ike/dataplane/espform_netns_integration_linux_test.go -- TestESPFormNFTReaderUnderUnitCapabilities, TestESPFormNFTWatchUnderUnitCapabilities, TestESPFormNFTWatchAcceptsCurrentNamespaceAtDescriptorZero, TestESPFormNFTWatchRefusesDifferentNamespaceUnderUnitCapabilities, TestESPFormNFTWatchRefusesDifferentNamespaceAtDescriptorZero, TestESPFormNFTWatchRefusesClosedNamespace, TestESPFormNFTWatchRefusesClosedLowNamespace -->

## Policy ownership

Two peers whose selectors overlap would otherwise take each other's kernel
policy. `policyOwners.claim` refuses the tunnel policy of a second peer on a
selector that the tunnel policy of a first one has.

Transport mode is compared for overlap as well as identity. Two clients behind
one NAT reach the server from one address, so their transport-mode selectors
differ only in protocol and ports (RFC 3948 Section 5.2). When a different owner
holds a transport-mode selector that overlaps the claimed one, `claim` refuses
with `TransportSelectorConflictError`, which disallows the conflicting
connection. Without this, the kernel's ordered search would send the overlap to
whichever client's SA ranks first. Here, tunnel-mode selectors are compared for
identity only, because an overlap between operator prefixes that priority orders
is a deliberate configuration.

A tunnel-mode overlap a PEER chose is refused earlier, by the IKE engine and for
every backend: the engine's cross-peer inner-selector registry
(`innerSelectorRegistry`, RFC 3948 Section 5.1) drops such a pair at narrowing
and refuses it at `installChildSA` before any dataplane call. It judges overlap
with `dataplane.PolicySelectorsOverlap`, the same predicate over `policyKey`
that `claim` uses for transport mode, so the two cannot disagree. The VPP and
noop backends run no `policyOwners`, which is why that guard does not live here.

The registry records transport-mode Child SAs as well. A tunnel one peer
negotiates around another peer's transport-mode address (an unbound peer
proposing TSi 198.18.0.9/32 and TSr 0.0.0.0/0 while the transport-mode peer at
198.18.0.9 holds 198.18.0.9/32 to 192.0.2.1/32) matches the same outbound packet
at one priority, which is the Section 5.1 confusion, so it is refused, and so is
a transport-mode connection inside another peer's tunnel, in either arrival
order, at narrowing and at install. Narrowing judges the answer in the mode the
Child SA it creates installs, which each exchange computes once and passes to
`narrowChildSelectorsIn`: the IKE_AUTH decision (`decidedChildMode`,
`sa.UseTransportMode`, read by no later exchange), the new-child decision
(`respondNewChild`), and for a Child SA rekey the mode the rekey negotiates
(`respondChildRekey`), so an IKE SA rekey, whose successor carries no IKE_AUTH
decision, changes nothing. The refusal names both peers and
the selector or pool fix on the tunnel peer. Only the overlap of two
transport-mode pairs is left to `claim` above (`conflictLocked`,
`bothTransport`), so it is refused once, with `TransportSelectorConflictError`.

The operator-ordered exemption applies to a tunnel against a transport-mode pair
as to two tunnels: both pairs operator-fixed, at different `policy-priority`
values (`operatorOrdered`). A pair is judged whole, as the policy it installs:
both prefixes, the protocol (the intersection of the two halves' protocols,
`childPolicyPair`) and both ports (`samePolicyPair`), so a pair that differs from
the configured selector only by its local port or its local prefix is the peer's
choice (`TestRFC3948ConfiguredSelectorNarrowedOnLocalPortRefused`,
`TestRFC3948ConfiguredSelectorNarrowedOnLocalPrefixRefused`). A tunnel pair is
operator-fixed only when it is exactly a traffic selector its operator configured:
a tunnel peer with no selector that proposes the pair between its own configured
addresses beside a full-tunnel peer is refused, whichever arrives second
(`TestRFC3948TunnelPeerOwnHostPairBesideFullTunnelRefused`). A
transport-mode pair is operator-fixed when it is exactly such a selector, or when
it is exactly the pair between the peer's configured `local-address` and
`remote-address` as host prefixes, /32 or /128, for any protocol and any port on
both halves (`classifyInnerPair`, `configuredHostPair`, `isConfiguredHost`),
because a transport-mode connection's selectors are its endpoint addresses and an
ordinary host-to-host peer configures no traffic selector. The operator wrote
those addresses and nothing else, so a pair the peer narrowed to one protocol or
one port on either half (TSi 198.18.0.9/32 TCP port 80, or TSi any with TSr
192.0.2.1/32 TCP port 80), or a host other than the configured address, is the
peer's choice, as inside a configured selector, and is refused against an
overlapping pair at any priority (`TestRFC3948OrderedTransportNarrowedToPortRefused`,
`TestRFC3948OrderedTransportLocalHalfNarrowedRefused`,
`TestRFC3948TransportPeerChosenHostBesideConfiguredTunnelRefused`). The refusal
(`innerSelectorTransportConflict`) names that traffic selector with both halves at
the connection's own host prefixes. So a transport-mode peer at 198.18.0.9 beside
a full-tunnel peer configured with 0.0.0.0/0 on both sides is served when the two
priorities differ, and the second to establish is refused when they are equal. A
peer whose `remote-address` is a DNS hostname, or whose local address is chosen
by the route or the interface, takes its configured host from the pair its connect
cycle measured: the address the name resolved to and the address it sends from
(`cycleRemoteAddress`, `cycleLocalAddress`, `engine/cycle_addr.go`). An SA no cycle
measured, whose leaf is not an address literal, has no configured host, so its
transport-mode pair is ordered only when it is exactly one of its configured
traffic selectors.

With no dataplane (`Get()` nil) nothing is installed, and the record is still
taken, so the control plane never holds two peers' Child SAs for one inner
address; `removeChildSAExcept` releases it at once. With a dataplane, the record
is released only after the removal (`releaseInnerRecord`), and only when every
policy the Child SA installed is gone by `policyGone`: removed, ENOENT, owned by
another peer, or refused as a dataplane with no XFRM (`isXFRMUnsupported`, the
same refusal on which `installChildSA` kept a degraded Child SA and its record).
The SPD ledger (`spdLeftover.record`) reads the same predicate, so the two never
disagree. It tells the entries of two peers on one selector apart (`spdLeftKey`),
because the removal of an entry that waits succeeds while the kernel still holds
the other one. Any other failure strands the record with the policies left. An
overlapping peer is then refused with `errInnerSelectorStranded`, whose text
names, for each policy, the removal command of the dataplane that holds it and
no configuration of the holder, which may have been removed. The command is the
backend's own (`dataplane.PolicyDeleteCommander`), named once when the record is
stranded (`policyDeleteCommand`): `ip xfrm policy delete` with every selector field
for XFRM, and `vppctl ipsec policy del` for VPP, written from the SPD entry the
VPP backend recorded, because VPP matches a delete on the whole entry, SA id
included, and the SA is already removed by then. The VPP backend's own retry deletes that same recorded entry
(`vppBackend.recordedEntry`): it prefers an orphaned PROTECT entry whose SA is
no longer live and whose recorded `spdOrigin` matches the policy's SA identity
(so a newly installed SA reusing a removed SA's `(SPI, dst, proto)` with a fresh
VPP `sad_id` neither hides the stranded entry nor loses its own live PROTECT
entry), then matches a live SA's exact `sad_id`, and drains identical duplicates
and remaining orphaned PROTECT entries one per call rather than refusing them as
ambiguous. When VPP refuses a delete (for example returning `-1` on a fast-path
SPD after an operator already ran `vppctl ipsec policy del`),
`removeRecordedSPDEntry` reads the SPD back via `ipsec_spd_dump`
(`spdEntryPresent`): if VPP no longer holds the entry, it forgets the record and
releases any `protectLocal` IKE bypass reference so the retry succeeds; if VPP
still holds it or the dump fails, it keeps the record and returns the error.
Outbound policies and template-free (BYPASS/DISCARD) policies upsert by selector
add-before-delete (`supersededSPDEntries`, `deleteSupersededSPDEntries`) while
inbound PROTECT entries coexist per `(selector, SaID)` during make-before-break
Child SA rekey (`RFC7296-2.8.1-1`), and `RemoveSA` deletes recorded PROTECT
entries referencing the retiring `sad_id` before calling `deleteSADAndVerify`
(which confirms via `ipsec_sa_v3_dump` that VPP actually removed the SA before
forgetting its identity). A rebuilt entry would name no SA, and the removal used
to answer `ErrNotSupported`, which `policyGone` reads as gone, so the record was
released with the entry still in VPP's SPD. A backend that names no command
(the noop one, whose removal never fails) is said to name none, with the
selector, rather than handed another backend's command. `retryStranded` removes
them again before each narrowing, before each claim and on each
`reconcilePeers`, one removal per policy each time with no goroutine of its own,
and releases the record once all are gone; a count of stranded records lets it
return at once when there is none. It retries through the dataplane that
installed the policies, which is the engine's one backend for its life
(`dataplane.Load` in `runEngine`). A claim by the same owner adopts each stranded
policy its own install re-creates (`adoptStrandedLocked`), because the upsert
makes the kernel entry the live Child SA's, and a later retry must not remove it.

The retry holds the registry's `retryMu` from its copy of the stranded records,
through every removal, to its last settle, and `claim` takes the same lock before
the registry's map lock (order `retryMu`, then `mu`; nothing takes them the other
way). Without it, a claim between a retry's copy and its removal adopted a policy
the retry then removed, deleting the new Child SA's live policy (the XFRM owner
check passes for the same owner, and the VPP backend checks none), and two
retries could both remove one policy, the second taking the policy another peer
had just installed on the freed selector. What the lock spans is bounded: one
netlink request or VPP API request per stranded policy.
<!-- source: internal/component/ike/dataplane/policy_owner.go -- policyOwners.claim, selectorsOverlap, PolicySelectorsOverlap, TransportSelectorConflictError -->
<!-- source: internal/component/ike/engine/inner_selectors.go -- innerSelectorRegistry, retryStranded, claim, policyDeleteCommand, adoptStrandedLocked, innerSelectorStrandedConflict, conflictLocked, bothTransport, innerSelectorTransportConflict -->
<!-- source: internal/component/ike/dataplane/policy_command.go -- PolicyDeleteCommander, XFRMPolicyDeleteCommand -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppBackend.PolicyDeleteCommand, vppBackend.RemovePolicyParams, vppBackend.recordedEntry, vppBackend.removeRecordedSPDEntry, vppBackend.spdEntryPresent, vppBackend.supersededSPDEntries, vppPolicyDelCommand -->
<!-- source: internal/component/ike/dataplane/vpp.go -- vppBackend.RemoveSA, vppBackend.deleteSADAndVerify, vppBackend.sadPresent -->
<!-- source: internal/component/ike/engine/child.go -- removeChildSAExcept, releaseInnerRecord, policyGone, removeStrandedPolicies -->

**A guard keyed on inequality is inert when both sides are empty.** The claim
refuses on `held != p.Owner`. Delete the owner at either producer and every
claim compares an empty string against an empty string, so the two-peer takeover
the guard exists to refuse is admitted in silence. The test that covered it
compared two empties, because its own fixture never set the field. Drive a guard
from the entry point that PRODUCES its input, never from the guard's own helper.

### One selector and several entries

The kernel holds one policy for each selector, direction and if_id, whatever the
priority, and Ze can want several there. The ledger keeps them in one ordered
list for each such identity (`policyOwners.lists`). The first entry is in the
kernel and the others wait. When the first one goes, the next is written over it
in one `XFRM_MSG_UPDPOLICY` (`takeOver`), so the lookup never holds neither.

| Place, lowest first (`policyPlace`) | Entry |
|---|---|
| Tunnel | A policy that protects: a Child SA's, or an OSPFv3 one |
| Operator | A `vpn ipsec policy` entry, without its gates |
| Node-wide | Any other node-wide entry, such as an interface exemption |
| Hold | The entry that drops the traffic of a tunnel while that is down |
| Pass on | The delivery entry and the outbound forward entry of a Child SA |
| Gate | The transit gate of an operator `bypass` |
| Final | The final entry of an SPD |

The place is not the priority, which orders entries of different selectors.

A hub with one `traffic-selector` for each pair of spokes needs the list. Its
tunnel to spoke A carries `10.2.0.0/16` to `10.1.0.0/16`, and its tunnel to spoke
B the reverse. The delivery entry of B then has the selector of A's outbound
tunnel policy, and the outbound forward entry of B that of A's forward tunnel
policy. The tunnel policy is the one that a packet from B to A must meet, so B's
entries wait behind it, and A's behind B's, whichever tunnel comes up first.

When A's tunnel goes, its hold takes its place at once, so what B then sends to A is
dropped (["The holds"](#the-holds)). B's delivery entry waits behind the hold.

While both tunnels are up, a packet from one spoke to the other goes into the other tunnel,
whatever the two `policy-priority` values. With one wide selector for each spoke the packet can
meet the forward entry of the tunnel that carries it on before the entry of the one that
brought it, and the optional template of that forward entry lets it pass (Decisions above).

A Child SA that goes takes only the policies that no other Child SA of its peer
still needs (`removeChildSAKeeping`), judged one at a time. The registry knows
them (`innerSelectorRegistry.installedOf`): the live one, the one a rekey retired,
and that of a parallel handshake. An install that the kernel refuses half way
gives each policy that it wrote over back to the Child SA that had it, with that
one's endpoints (`rollbackChildPolicies`). A peer may answer a
rekey of {X} with {X, Y}. The policies of X then belong to the new Child SA, and
removing them with the old one would put another peer's delivery entry over a live
tunnel.

| Event | What the backend does |
|---|---|
| An entry is installed where one that comes before it is | No kernel call, success. It waits (`yield`). The same entry again, by a rekey or a reload, replaces what waits |
| An entry is installed where only entries that come after it are | One update, which replaces the one in the kernel. They wait (`claim`) |
| The entry in the kernel is removed and another one waits | One update with the next entry, and no delete (`takeOver`) |
| An entry that waits is removed | No kernel call, success (`deleteThenRelease`) |
| An entry that Ze does not record is removed, and Ze has another one there | No kernel call. `ENOENT` when the two may share the selector, which is the repeated removal of a tunnel that is gone, and `PolicyOwnedError` when they may not. The engine reads both as gone (`missingEntry`) |
| The kernel refuses any of these | The kernel and the list stay as they were, and the error goes to the caller. A removal is tried again like any failed removal |

`sharesSelector` decides which two may have one selector. `claim` and
`deleteThenRelease` refuse the others with `PolicyOwnedError`: two tunnel policies
of two peers; and an operator entry at the selector of a
tunnel policy, a hold or a forward entry, in either order of arrival. An operator entry
may have the selector of a delivery entry, which then waits. An interface exemption may
share any selector (ranking behind tunnels and operator entries and ahead of holds,
delivery and forward entries, gates and the final entry). A gate and the final entry
may wait behind a tunnel policy. Two peers can want one hold: it stays until the last of
them goes. The commit check asks the same function (`PoliciesMayShareSelector`). An entry
has an owner when it protects, when a Child SA
installed it, or when it is a hold (`ownedEntry`). Every other one belongs to the node, and the refusal
names it by its role.

The engine tells the two apart too: a gate and another entry on one selector are two
records in its reconcile, its exit ledger and the doctor (`spdSelector`). So a commit that
swaps the sides of a `bypass` removes the old half from under which the new gate waits.

`show vpn ipsec dataplane policy` lists the entry that is in the kernel. Of those
that wait, it names the final entry, or the hold of a tunnel that is up, in
`displaced-final-entry`.
<!-- source: internal/component/ike/dataplane/policy_final.go -- policyPlace, placeOf, sharesSelector, yield, takeOver, missingEntry -->
<!-- source: internal/component/ike/dataplane/policy_owner.go -- policyOwners, claim, label, annotate, deleteThenRelease, ownedEntry, PolicyOwnedError -->
<!-- source: internal/component/ike/engine/child.go -- removeChildSAKeeping, policiesNotIn, sameInstalledPolicy, rollbackChildPolicies, rollbackSurvivors -->
<!-- source: internal/component/ike/engine/inner_selectors.go -- innerSelectorRegistry.installedOf -->
<!-- source: internal/component/ike/engine/spd_left.go -- spdLeftKey, spdLeftover.record -->
<!-- test: internal/component/ike/dataplane/xfrm_one_selector_linux_test.go -- TestOneSelectorKeepsTheFirstEntry -->
<!-- test: internal/component/ike/engine/hub_selector_pairs_integration_linux_test.go -- TestHubWithASelectorForEachPair -->

An owned PROTECT install over a catch-all is not refused: a peer that negotiates
the wildcard of a family (0.0.0.0/0 to 0.0.0.0/0, any protocol and port)
installs its PROTECT policies on the selector of the final entry of its SPD, the
node-wide catch-all at if_id 0 or the catch-all of the XFRM interface it is
bound to, and the kernel holds one of the two. While the PROTECT policy is live
it is that lookup's final entry. It matches every packet the catch-all would, so
RFC 4301 Section 5 ("If no policy is found in the SPD that matches a packet (for
either inbound or outbound traffic), the packet MUST be discarded.") has no
packet left to speak of in that direction and family, and it passes none in
clear. The value of `unmatched` does not change that: a bypass catch-all would
pass only what no other entry matched. So the final entry waits behind it in the
list:

| Event | What the backend does |
|---|---|
| The catch-all is installed again, on a reload or by the address worker, while the PROTECT policy is live | No kernel call, success. The entry kept is replaced, so a changed `unmatched` is what comes back (`yield`) |
| The peer's PROTECT policy is removed | One `XFRM_MSG_UPDPOLICY` of the kept catch-all, which replaces the PROTECT policy; no delete is sent, so the lookup never holds neither (`takeOver`). If the kernel refuses it, the PROTECT policy and its record stay and the removal is retried like any failed removal |
| The catch-all is removed while the PROTECT policy is live | No kernel call; the entry that waits is dropped, and the PROTECT policy's removal is then a plain delete (`deleteThenRelease`) |
| A peer's delete arrives where the catch-all itself holds the selector (a rollback of a policy that was never installed) | No kernel call, `ENOENT`: a delete would remove the catch-all |
| A peer's template-free allow is installed on a selector a final entry holds | Refused with `PolicyOwnedError`: an allow cannot stand in for a final entry. No Child SA builds one on the wildcard |

`show vpn ipsec dataplane policy` lists no catch-all row for that direction and
family then, so the PROTECT row carries `displaced-final-entry` (`catch-all` or
`interface-catch-all`) and `displaced-final-action` (the disposition that comes
back), from `PolicyInfo.Displaced`. The forward lookup is not part of this on
XFRM: its final disposition is the namespace default (`ApplyForwardDefault`),
not a policy, so a wildcard peer's FWD PROTECT policy shares an identity with
nothing and the default is in force again the moment that policy is deleted.
strongSwan reaches the same kernel state by keeping every policy requested for
one selector and direction in a priority-ordered list, installing the first and
installing the next when the first is deleted (`kernel_netlink_ipsec.c`,
`add_policy`, `del_policy`).
<!-- source: internal/component/ike/dataplane/policy_owner.go -- claim, deleteThenRelease, PolicyOwnedError -->
<!-- source: internal/component/ike/dataplane/policy_final.go -- finalEntry, yield, takeOver, DisplacedFinalEntry -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- InstallPolicy, RemovePolicyParams -->

Installation and readback use the same ownership key. A nil selector becomes the
wildcard for the family the netlink API writer selects: the destination prefix's
family, or IPv4 when the destination is nil. Explicit full-tunnel prefixes compare
equal to that wildcard, while IPv4 and IPv6 remain separate policies. Readback
retains the kernel prefixes and port masks; a foreign partial-mask policy cannot
borrow the owner of an exact-port policy.
<!-- source: internal/component/ike/dataplane/policy_owner.go -- policyKey, cidrKey -->
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- policyInfoFromKernel -->

The SAD reader translates the kernel's `XFRM_INF` hard byte and packet limits to
the public zero value for unlimited. Every finite `uint64` limit is retained.
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- hardLimitFromKernel, saInfoFromState -->

<!-- source: internal/component/ike/dataplane/policy_owner.go -- policyOwners.claim, policyOwners.release, PolicyOwnedError -->
<!-- source: internal/component/ike/engine/child.go -- childPolicies, firstSharingSelector, samePolicySelector -->

## MOBIKE migration

`TunnelMigrator` is a backend capability, separate from installing a new SA.
Migration must preserve the live outbound sequence, replay window, keys and
lifetime. Deleting a state and reinstalling its original keys would reset the
sequence under the same key; it is not an implementation of migration.

The engine waits for a valid COOKIE2 response, then migrates both current Child
states and their policies. It also moves a superseded pair still awaiting the
peer's Delete, without moving shared policies twice; distinct selectors retain
their own migrated policies. Inner selectors and policy ownership do not change.
Child rekey inherits the migrated addresses and UDP mapping rather than returning
to the configuration's original endpoints. Its replacement inbound state's watch
uses those mapped ports when either path turns bare ESP into ESP-in-UDP, just as
its kernel state does.

A parallel responder handshake and the old owner's migration are serialized from
Child installation through publication. Once that handshake publishes
`pendingChild`, the retiring owner's COOKIE2 answer no longer moves Child policies:
their templates now belong to the Child that cleanup and promotion will retain.

The Linux capability uses the atomic `XFRM_MSG_MIGRATE_STATE` API. The factory
probes it before advertising `TunnelMigrator`; legacy `XFRM_MSG_MIGRATE` does not
provide the required locked replay-state transfer. An ordinary backend migration
error restores the old endpoints. A failed rollback removes both endpoint
candidates and reports `ErrTunnelMigrationLost`; failed deletions remain tracked
for teardown. The engine closes a MOBIKE IKE SA after either migration failure,
retiring the Child pair instead of reinstalling its keys. A NAT rebind without
MOBIKE (`rebindChildSAs`, ipsec-9 "The rebind") closes the IKE SA on
`ErrTunnelMigrationLost`, and for a transport-mode Child SA whose peer changed
address, which no migration or rekey can follow; after any other migration failure
the old endpoints stand, and it rekeys the Child SA onto the new endpoint instead.

The dataplane package is registered in the native QEMU integration pass.
`TestXFRMMigrationPreservesLiveKernelState` covers legacy, bitmap and ESN replay
state and lifetime counters; the rollback tests cover policy-write failure,
failed restoration and teardown retries. `TestXFRMMigrationKeepsOutboundSequenceOnPeerWire`
reads real ESP packets in a second namespace before and after movement.
`TestXFRMMigrationRekeyReceiverUsesMappedPorts` observes the production receiver's
UDP datagram after installing a Child with a translated peer port. A capability
skip is not migration evidence: these checks need the migration-capable kernel.

<!-- source: internal/component/ike/dataplane/dataplane.go -- TunnelMigration, TunnelMigrator, ErrTunnelMigrationLost -->
<!-- source: internal/component/ike/engine/mobike.go -- migrateMobikeChild, migrateMobikePair -->

## Inbound classification

`inbound.go` classifies inbound INFORMATIONAL and CREATE_CHILD_SA messages for
an established SA. The negotiation itself is driven by the owner loop, described
in `docs/architecture/ike/ipsec-13-rekey-wire.md`.

A CREATE_CHILD_SA request from the peer is classified by its payloads, in this
order (`handleCreateChildSAOwned`):

| The request carries | It is | Ze answers |
|---------------------|-------|------------|
| a REKEY_SA notify | a Child SA rekey (RFC 7296 Section 1.3.3) | `respondChildRekey` |
| TSi or TSr, no REKEY_SA | a new Child SA (Section 1.3.1), with or without KEi | `handleNewChildRequest`: NO_ADDITIONAL_SAS while the session holds its one Child SA (Section 1.3); on a childless IKE SA, `respondNewChild` creates it |
| KEi and no TS | an IKE SA rekey (Section 1.3.2, `{SA, Ni, KEi}`) | `respondIKERekey` |
| none of these | neither | NO_PROPOSAL_CHOSEN (Section 2.21.3) |

The TS payloads, never the KE payload, separate a new Child SA from an IKE SA
rekey, because a new Child SA with PFS carries KEi too.

On a childless IKE SA, in either IKE role, `respondNewChild` (`create_child.go`)
answers the request with `{SA, Nr, [KEr,] [N(USE_TRANSPORT_MODE),] TSi, TSr}`.
It reads the session's configured esp-group, never `sa.ESPGroup`, which holds
whatever IKE_AUTH left when its Child SA was refused. The esp-group's `pfs` leaf
decides whether KEi is required, as on the rekey path: a KEi in another group
draws INVALID_KE_PAYLOAD naming the IKE SA's group. The selectors are narrowed
with no floor, because the creation replaces no SA. The Child SA is keyed from
this exchange's Ni and Nr, plus the D-H secret when KEi was sent (Section 2.17),
with Ze as the responder of the exchange, whatever its IKE SA role. It is built
by `newChildSA`, the builder `createFirstChildSA` uses for the IKE_AUTH Child SA,
and installed before the answer is sent. The owner loop then starts its lifetime
and emits `child-up` and the route add, not a rekey event. A refusal answers the
error notify `notifyForRefusal` names and leaves the IKE SA up and childless
(Section 1.3.1, "A failed attempt to create a Child SA SHOULD NOT tear down the
IKE SA").

Only the IKE SA initiator asks for the Child SA it lacks, so two Ze peers never
collide on it. `runEstablished` starts `childCreateSchedule` when IKE_AUTH left
the initiator childless. It starts it too when this node could not install or bind
the IKE_AUTH Child SA (`errChildInstall` or `errChildBinding`: a refused
`InstallSA`, or a `vti` bind that `resolveIfID` cannot resolve), and when it could
not build that Child SA (`errChildProposal`, `errChildKeying`, `errChildAddress`,
or no peer SPI recorded), every cause `createFirstChildSA` answers but
`errChildNoIKEKeys`, the IKE SA's own failure, which still ends it. Only the
initiator resolves the binding there: a responder resolved it in IKE_AUTH
(`selectAuthChildSA`). In that case it
first sends a Delete for the ESP pair (`sendDeleteESP`), so the peer holds no
Child SA this node does not, and keeps the IKE SA rather than end it: ending it
re-ran the whole handshake about once a second while the cause lasted. Its warning
carries `childInstallRefusedFix`, the fix of the operator error the refusing
producer wrote, such as the ESP form receiver's TUN refusal. The owner tick calls
`serviceChildCreate`: the first
request goes 30 s after establishment, and each refusal doubles the wait up to
300 s. The request is `{[N(USE_TRANSPORT_MODE),] SA, Ni, [KEi,] TSi, TSr}` from
the configured esp-group, with KEi in the IKE SA's group under `pfs`. No request
goes out while our IKE SA rekey is pending, while a peer IKE SA rekey awaits its
swap (Section 2.8), or while the request window is held. `finishChildCreate`
routes the answer: TEMPORARY_FAILURE waits 60 s, NO_ADDITIONAL_SAS re-establishes
the IKE SA, INVALID_KE_PAYLOAD naming a configured group retries at once in it,
and any other refusal keeps the IKE SA and backs off. A refused creation sets no
Child or IKE rekey hold. An answer this node refuses after the peer accepted it
(a missing KEr, for example) is followed by a Delete for the pair, and so is a
success that arrives after the peer created the session's Child SA meanwhile. The
schedule lives on the session, so an IKE SA rekey keeps it.

<!-- source: internal/component/ike/engine/established.go -- runEstablished, the errChildInstall and errChildBinding arm, the errChildNoIKEKeys arm and the build-failure arm -->
<!-- source: internal/component/ike/engine/create_child.go -- childCreateSchedule, childCreateFirst, childCreateMax, childInstallRefusedFix, childRekeyRefusedFix, ikeRekeyRefusedFix, errChildProposal, errChildKeying, errChildNoIKEKeys, errIKEProposal, errIKEKeying -->
<!-- source: internal/component/ike/engine/child.go -- createFirstChildSA -->

A Child SA rekey answer behaves the same way. An answer carrying an error
notification is the peer's refusal and is routed by the notification. An answer
carrying none means the peer installed the new pair, so when this node refuses it
(no Nr, a selector answer it will not adopt, an offer it never made), the rekey
response handler sends a Delete listing its own inbound SPI of the new pair (RFC
7296 Section 1.4.1), keeps the Child SA in use, and holds the next attempt for
`rekeyRefusedWait` ("A rekey the peer refuses" below). The fix it logs says which
end failed (`childRekeyRefusedFix`): `childRekeyFixAnswer` blames the peer's answer,
and an install this node's dataplane refused, an overlap with another peer's tunnel,
an esp-group of this node that does not resolve or a failed key derivation
(`errChildInstall`, `errChildProposal`, `errChildKeying`) names this node and its own
fix. Several traffic-selector pairs in the answer to a transport-mode rekey
(`errTSTransportPairs`) can be a legal answer Ze cannot hold, so that fix names both
ends. An IKE SA rekey makes the same choice (`ikeRekeyRefusedFix`): an ike-group that
does not resolve (`errIKEProposal`) or a failed key derivation (`errIKEKeying`) names
this node, and every other cause names the peer's answer.

A rekey installs the mode its own exchange negotiates, and a Child SA rekey is a
Child SA creation for that purpose. `initiateChildRekey` puts
`N(USE_TRANSPORT_MODE)` after `N(REKEY_SA)` when the retired SA runs transport mode
(RFC 7296 Section 1.3.3: "when rekeying a transport mode SA, the
USE_TRANSPORT_MODE notification will be used"). `respondChildRekey` computes the
mode once: transport only when the request carries the notification and the retired
SA runs transport, tunnel otherwise (Section 1.3.1: "Except when using this option
to negotiate transport mode, all Child SAs will use tunnel mode."). That one value
gates the Section 2.23.1 substitution and single-address rule, builds the
replacement (`newRekeyedChild` takes it), and decides the echo, so a request without
the notification for a transport SA is answered without it and installs tunnel at
both ends, and a transport request on a tunnel SA is declined the same way. Behind a
NAT the same request installs nothing: judged in tunnel mode, the proposal gets no
Section 2.23.1 substitution, so it names the NAT's public address for this node and
falls outside the retired SA's host pair, and the Section 2.9.2 floor (the rekeyed
SA's selectors are the scope in use) refuses it with TS_UNACCEPTABLE, which keeps the
transport Child SA running (`TestChildRekeyWithoutTransportNotifyBehindNATIsRefused`). A
request without it asks for tunnel mode, and a peer behind a NAT
then skips its own Section 2.23.1 substitution: strongSwan 5.9.14 answered such a
rekey with TS_UNACCEPTABLE after a NAT rebind. An answer to a transport-mode rekey
that leaves the notification out established a tunnel-mode SA at the peer (Section
1.3.1), so `applyChildRekeyResponse` refuses it with
`errChildRekeyTransportDeclined`, and the handler deletes the new pair, holds the
next attempt for `rekeyRefusedWait` (the peer's configuration decides the answer,
so an immediate retry draws the same one), and logs `childRekeyFixTransport`. An
answer that keeps transport mode is read in transport mode whatever the IKE SA
went through: `applyChildRekeyResponse` passes the retired SA's mode to
`recordInitiatorSelectorsIn`, which substitutes a NATed answer back into this
node's address space (Section 2.23.1) and refuses more than one pair
(`errTSTransportPairs`).

<!-- source: internal/component/ike/engine/rekey.go -- initiateChildRekey, applyChildRekeyResponse, respondChildRekey, errChildRekeyTransportDeclined -->

<!-- source: internal/component/ike/engine/inbound.go -- inbound message classification, handleNewChildRequest, hasTSPayload, handleCreateChildSAOwned -->
<!-- source: internal/component/ike/engine/create_child.go -- respondNewChild, newChildSA, parseNewChildRequest, serviceChildCreate, finishChildCreate, childCreateSchedule -->
<!-- source: internal/component/ike/engine/delete.go -- Child SA teardown over INFORMATIONAL -->
### The IKE bypass is on Ze's own IKE sockets

RFC 4301 Section 5.2: "(This implies that IKE traffic MUST have an explicit BYPASS
entry in the SPD.)" Ze's entry is per socket, as strongSwan's is
(`add_socket_bypass` in `kernel_netlink_ipsec.c`, which charon's socket-default
plugin calls on every IKE socket). `newTransport` calls `dataplane.BypassIKESocket` on every
IKE socket before it returns it, the UDP 500 socket and the NAT-T socket alike, the
shared wildcard NAT-T socket MOBIKE uses included: an `IP_XFRM_POLICY` allow policy
with no template and a zero selector, once per direction. MOBIKE opens no socket of
its own; it finds a moved source with `RTM_GETROUTE` (`routeSourceTo`).

The kernel consults a socket's own policy before any SPD entry and never reaches
the SPD when it matches: `xfrm_lookup_with_ifid` takes `sk->sk_policy[XFRM_POLICY_OUT]`
for an outbound datagram, and `__xfrm_policy_check` calls `xfrm_policy_lookup` only
when `xfrm_sk_policy_lookup` found nothing. UDP runs the inbound check with the
socket known (`udp_queue_rcv_one_skb`, before the ESP-in-UDP handler), so an IKE
datagram on port 4500 passes and encapsulated ESP is still decapsulated and checked
against the SPD as before. The exemption therefore covers exactly the datagrams that
start or end on Ze's IKE sockets, whatever the peer's address or port after a NAT
rebinding or a MOBIKE move, under `unmatched bypass` and `unmatched discard` alike,
and whatever rank an operator entry or a Child SA policy takes.

It replaced a node-wide SPD bypass on UDP source port 500 and 4500 (out) and
destination port 500 and 4500 (in) at priority 100. That entry also matched a
protected host's forwarded datagram from those ports, which then left in clear where
the tunnel should have carried it (`TestRFC4301TransitFromIKEPortIsNotBypassed`).

No SPD rank is reserved for IKE any more. The band at 100 and below, which kept an
operator `order` and a peer's `policy-priority` from outranking the node-wide entry,
went with it: both leaves take any rank from 1 to 2147483647 (`spdRankMin`,
`spdRankMax`), and an entry at rank 1 still cannot capture the IKE exchange, because
the socket policy is consulted first. Rank 0 stays refused: `childPairPolicy` reads a
zero peer rank as unstated and installs `PriorityChildSA`, and the kernel breaks an
equal-priority tie by insertion order.

The policy lives and dies with its socket: nothing installs or removes it at apply
or exit, and `ip xfrm policy flush` does not touch it. Its priority carries
`dataplane.PriorityIKESocket` as a mark the kernel never matches, so the
listing names the row `ike-bypass` with SPD `socket`, and the application override
doctor check does not report it. The guard admits the `setsockopt` because Ze's own
process makes it. A failed `setsockopt` is logged at Warn and the socket is kept,
as strongSwan does; the transport keeps the refusal (`exemptFromIPsec`,
`BypassError`), and the engine's `ipsec-ike-socket-bypass` doctor check reports
each socket it holds that carries one, under `doctor-ipsec-ike-socket-bypass`.
The errno names the cause, and both texts take it from the transport
(`bypassFaultOf`, `BypassCause`, `BypassFix`): `do_ip_setsockopt`
(`net/ipv4/ip_sockglue.c`) answers `EPERM` to a process without `CAP_NET_ADMIN`
before anything else; a kernel without `CONFIG_XFRM` answers `ENOPROTOOPT` from
the `xfrm_user_policy` stub in `include/net/xfrm.h`; `EACCES` comes from the
security module's `security_socket_setsockopt`; any other answer, such as the
`EINVAL` `xfrm_user_policy` keeps when no key manager compiles the policy, is
reported as unclassified with both fixes.

On VPP the kernel socket policy decides nothing: VPP's SPD lives in VPP and never
reads it. The VPP backend carries the bypass in its own SPD instead
(`ensureIKEBypass`). Each PROTECT entry it installs brings four BYPASS entries for
its local tunnel end, the address Ze's IKE runs on for that tunnel
(`vppIKEEndpoint`): UDP 500 and 4500, outbound and inbound, with that one address
and port on the local side and every address and port of the family on the remote
side, so a NAT rebinding or a MOBIKE move still matches (`vppIKEBypassEntries`).
They rank at `vppIKEBypassPriority`, the largest priority VPP holds, and the backend
refuses any entry whose rank would reach it, so no PROTECT, DISCARD or BYPASS entry
ties with them or outranks them. The first PROTECT entry that names an endpoint installs its entries, and the
removal of the last one that names it, or the backend's close, removes them
unless `SetPolicyInterface` holds that endpoint in `wanIKEAddrs` for the bound
WAN interface (binding Ze's SPD to `vpn ipsec interface` installs the WAN
interface's UDP 500/4500 BYPASS entries before binding the interface, so peer
IKE crosses the WAN even when only operator BYPASS or DISCARD entries exist and
no PROTECT entry is installed yet).

Upstream VPP v26.06's inbound matcher ignored protocol and ports on inbound
BYPASS and DISCARD entries (`ipsec_input_policy_match` and
`ipsec6_input_policy_match`, `src/vnet/ipsec/ipsec_input.c`), which let SA-less
ESP and AH addressed to the tunnel end match these UDP 500/4500 IKE BYPASS
entries instead of being discarded per RFC 4301 Section 5.2. Ze's VPP patch
`third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch`
enforces L4 protocol and port matching on inbound BYPASS and DISCARD entries in
priority order, classifies RFC 3948 UDP 4500 IKE and keepalives separately from
ESP-in-UDP, and excludes BYPASS and DISCARD from `ipsec4_in_spd_hash_tbl`, so
SA-less ESP and AH cannot match these IKE BYPASS entries and are discarded
inside `ipsec4/6-input-feature`.

On the outbound side, `esp4/6-encrypt` forwards each outer tunnel packet via
`ort->dpo` onto the bound WAN interface. Those packets re-enter
`ipsec4/6-output-feature` with no skip flag. Each outbound tunnel `PROTECT`
entry therefore refcounts one outbound-only BYPASS entry (`local/32 -> remote/32`,
protocol `ESP` or `AH`, priority `vppIKEBypassPriority`,
`PolicyRoleTunnelEncapBypass`). `ensureTunnelEncapBypass` installs it and
`releaseTunnelEncapBypass` removes it. Ze never installs an inbound equivalent,
so inbound SA-less ESP and AH remain governed by active inbound SAs and
operator SPD rules.

<!-- source: internal/component/ike/dataplane/vpp_policy.go -- ensureIKEBypass, releaseIKEBypass, vppIKEBypassEntries, vppIKEBypassPriority, vppIKEEndpoint, ensureTunnelEncapBypass, releaseTunnelEncapBypass -->
<!-- source: internal/component/ike/dataplane/ike_socket_bypass_linux.go -- BypassIKESocket, ikeSocketPolicy -->
<!-- source: internal/component/ike/ipsec/validate.go -- spdRankMin, spdRankMax, ValidatePolicyOrder -->
<!-- source: internal/component/ike/transport/udp.go -- newTransport, exemptFromIPsec, BypassError -->
<!-- source: internal/component/ike/dataplane/override_guard.go -- PriorityIKESocket, PriorityESPFormSocket -->
<!-- source: internal/component/ike/engine/doctor_ike_socket_bypass.go -- answerIKESocketBypass -->
<!-- source: internal/component/ike/dataplane/policy_role.go -- socketPolicyRole -->

## INFORMATIONAL requests, the window and retransmission

`maintainSA` (`established.go`) is the owner loop of an established SA: one
goroutine, a one-second ticker, and sole ownership of `sa.NextMsgID`, the SK keys
and the request window. Every request Ze raises after IKE_AUTH is built there:
the DPD probe (`sendDPD`, `dpd.go`), the rekey (`startChildRekey`,
`startIKERekey`), the Delete (`delete.go`), the INVALID_MESSAGE_ID notify, MOBIKE
address updates and return-routability checks, and the padded path probe below.

Ze declares a window of one (RFC 7296 Section 2.3), so `reserveRequestWindow`
(`msgid.go`) claims the one slot before a request is built and binds it to the
current `NextMsgID`; `advanceMsgID` moves the counter after the send. Only an
AUTHENTICATED response frees the slot (`answerAuthenticatedResponse`, called from
the two post-decrypt sites in `handleOwnedInbound`), and a request that holds it
is repeated until it is answered or the SA is deemed failed (Section 2.1):

| Holder | Repeats through | Fails the SA through |
|--------|-----------------|----------------------|
| DPD probe | its own copy, on the liveness backoff (`retransmitDPD`) | the liveness budget (`dpdState.timedOut`) |
| rekey | its own copy (`serviceRekeyRetransmit`) | its retransmit budget |
| Delete, INVALID_MESSAGE_ID, MOBIKE, path probe | the window's slot, `armRequestRetransmit` then `serviceRequestRetransmit`: 3 repeats, 500 ms doubling to 60 s | `serviceRequestWindow`: `StateDead` once `requestWindowTimeout` (30 s) passes |

A tick raises a NEW liveness probe last, after the rekeys it owes. A rekey runs
against a hard lifetime and a new probe has no deadline, so a due rekey takes the
window and the probe waits for a later tick. Raised first, the probe took the
window that a link's return had just freed, the overdue rekey waited one more
tick, and the hard lifetime ended the SA in that tick. A dead peer is still found:
an unanswered rekey ends the SA through its own budget (RFC 7296 Section 2.4,
"repeated attempts to contact it have gone unanswered"), and a rekey that an
answer holds back leaves the window to the probe.

<!-- source: internal/component/ike/engine/established.go -- maintainSA, serviceChildRekeyTrigger -->
<!-- source: internal/component/ike/engine/dpd_rekey_order_test.go -- TestDueRekeyTakesTheWindowBeforeANewProbe -->

`serviceRequestWindow` has two exits and no third: a response, or `StateDead`.
It releases no window without a response and rewinds no message id. The loop's
`StateDead` arm then runs `cleanupChild` and returns `errSADeletedByPeer`, so
`PeerSession.run` reconnects.

## A rekey the peer refuses

A CREATE_CHILD_SA response that answers a rekey with an error notify carries the
notify alone. `rekeyRefusal` (`rekey.go`) reads it before either rekey path walks
the payloads, so the refusal is reported as itself and never as a missing Nr
(RFC 7296 Section 3.10.1). The soft lifetime is a level trigger: each answer
below that does not end the SA either changes what the next attempt sends or arms
a hold, or the one-second ticker would resend the refused rekey on every tick until
the hard lifetime.

| Answer | What ze does | Source |
|--------|--------------|--------|
| TEMPORARY_FAILURE | keeps the SA, holds the rekey for `temporaryFailureBackoff` (60 s); the path probe also waits | RFC 7296 Section 2.25 |
| NO_ADDITIONAL_SAS | re-establishes: the delete-and-create fallback | RFC 7296 Section 4 |
| CHILD_SA_NOT_FOUND, on a Child SA rekey | re-establishes, which deletes the Child SA and builds a new one | RFC 7296 Section 2.25 |
| INVALID_KE_PAYLOAD naming a group the operator configured for this peer (a DH group in its ike-group proposals) that the peer has not refused for this SA, on a request that carried KEi | keeps the SA, retries on the next tick with KEi in that group | RFC 7296 Section 1.3 |
| any other error notify, recognized or not (NO_PROPOSAL_CHOSEN, TS_UNACCEPTABLE, an unusable INVALID_KE_PAYLOAD, ...) | keeps the SA; every configured proposal is now refused, so the rekey waits `rekeyRefusedWait` (15 s less up to 10% jitter), then the record is cleared and the cycle restarts | RFC 7296 Sections 1.3.1 and 3.10.1 |
| an IKE SA rekey answer with no error notify that Ze refuses (a missing payload, several proposals, no usable SPI, a suite Ze did not offer, ...), or that this node cannot use (its ike-group does not resolve, the new keys cannot be derived) | keeps the SA, waits `rekeyRefusedWait`, then rekeys again: the next attempt likely ends the same, and each one can leave the peer an IKE SA Ze does not hold. The logged fix names the end that failed | RFC 7296 Section 3.3.6 |
| the same on a Child SA rekey, a tunnel-mode answer to a transport-mode rekey, a rekey this node has no UDP encapsulation port for and a dataplane that refused the install included | deletes the new pair, keeps the SA, waits `rekeyRefusedWait`, then rekeys again | RFC 7296 Sections 1.3.1 and 1.4.1 |

Re-establishing is the owner loop's `reestablish` exit (`maintainSA`,
`established.go`). Besides the two refusals above (and NO_ADDITIONAL_SAS on a
Child SA creation), the same exit serves a peer's Delete of the live Child SA (the
session reconnects rather than staying up childless, owner decision Q-5 of the
childless IKE SA spec), a MOBIKE update that fails, and a rebind that cannot
follow the peer. Each path reaches it on an authenticated message the peer just
sent, so the peer is responding. Before the exit drops the IKE SA it sends a
Delete for it through `sayGoodbye`, because the peer still holds that IKE SA: RFC
7296 Section 2.4 says an endpoint closing an IKE SA "SHOULD send a Delete payload
indicating that it has closed the IKE SA unless the other endpoint is no longer
responding". When the message that raised the exit is itself the answer to our
outstanding request (a rekey response that arrived from a new endpoint and drew
the rebind exit), that answer frees the request window before the rebind runs,
so the Delete leaves at once and the closing SA applies nothing else from the
response. Otherwise `sayGoodbye` first waits up to `goodbyeWindowWait` (2 s) for
an outstanding request of ours, and sends nothing if no authenticated answer
arrives in that time. Without the Delete, strongSwan 6.x, which re-creates a
reloaded Child SA in place with CREATE_CHILD_SA, drew an unprotected
INVALID_IKE_SPI on an IKE SA it still believed in.

A request that deletes the IKE SA itself never takes this exit, even when it
also names the live Child SA: the peer has closed the IKE SA at both ends, so no
Delete is owed. `handleInformationalOwned` (`inbound.go`) clears the reestablish
outcome, and the `StateDead` arm ends the session with `errSADeletedByPeer`,
which reconnects without a goodbye. The SA remembers that the peer deleted it
(`peerDeletedIKE`), and `sayGoodbye` sends nothing for such an SA, so a datagram
queued behind the peer's Delete, or read while `sayGoodbye` waits, cannot raise
a goodbye for it either.

The exception is a reauthentication the peer started (RFC 7296 Section 2.8.3:
new IKE SA, new Child SAs, then the Delete of the old IKE SA). Once the
successor's Child SA is installed, the peer's Delete of the old IKE SA, or the
supersede signal, whichever the owner loop reads first, ends the old SA's owner
loop and the run loop adopts the successor instead of reconnecting:
`runResponder` for a `respond` peer, `adoptPeerStartedSuccessor` in
`runInitiator` for an `initiate` peer. A Delete that arrives after the adoption
names an SA no longer in the SATable. A successor still without a Child SA is
deleted and the session reconnects.

<!-- source: internal/component/ike/engine/reauth_receive.go -- adoptPeerStartedSuccessor -->

The one IKE SA Delete that does take the exit is the peer's Delete of the OLD
IKE SA after it rekeyed the IKE SA, when the same request also deletes the live
Child SA. The response is empty, as for every request that deletes an IKE SA
(RFC 7296 Section 1.4.1). The peer now holds only the new IKE SA (Section 2.8:
the old SA's Delete "MUST be the last request sent over the old IKE SA"), so the
goodbye goes out under the new SA, which then forgets its keys, because nothing
adopts it.

<!-- source: internal/component/ike/engine/established.go -- maintainSA, sayGoodbye -->
<!-- source: internal/component/ike/engine/inbound.go -- handleOwnedInbound, handleInformationalOwned -->

`rekeyRefusalRecord` (`rekey.go`), one per rekey kind on the SA, records what the
peer refused, and no refused group is offered again until every one is refused. The
record is then cleared and the rekey waits `rekeyRefusedWait`, so a refused group is
offered again only after that wait and no answer can loop. Ze sends every configured proposal in one SA payload, so a refusal that names
no group refuses all of them at once; the group of the KEi is the only part of an
offer ze can change and send again. Ze never picks a group the operator did not
configure, and a request that carried no KEi (PFS disabled) is not given one. A
successful rekey clears the record.

The waits are separate per kind (`childRekeyRefusedUntil`, `ikeRekeyRefusedUntil`
in `reconcile.go`), so a refused IKE SA rekey does not stop a Child SA rekey. A
refusal does not hold the path probe, because a peer that refused a proposal is not
mid-rekey. Each refusal wait ends with the SA it is for: a new Child SA clears the
first (`setChildSA`) and a new IKE SA the second (`setSA`), whichever end or exchange
made it. The TEMPORARY_FAILURE holds outlast the SA, because RFC 7296 Section 2.25
makes Ze wait for an operation the peer is running, and a new SA does not show that
the operation is over.

The waits do not look at the hard lifetime. A refusal close to it may leave one retry
or none before the hard lifetime ends the SA.

<!-- source: internal/component/ike/engine/rekey.go -- rekeyRefusal, rekeyRefusedError, rekeyRefusalRecord, initiateChildRekey, initiateIKERekey -->
<!-- source: internal/component/ike/engine/inbound.go -- handleCreateChildSAOwned, refuseRekey -->
<!-- source: internal/component/ike/engine/established.go -- rekeyRefusedWait, startChildRekey, startIKERekey -->
<!-- source: internal/component/ike/engine/reconcile.go -- setChildSA, setSA -->
<!-- test: internal/component/ike/engine/rekey_hold_end_test.go -- TestRefusalHoldEndsWithItsSA -->
<!-- test: internal/component/ike/engine/child_rekey_fix_test.go -- TestChildRekeyRefusedAnswerNamesTheEndThatFailed, TestChildRekeySeveralTransportPairsNamesFix, TestIKERekeyRefusedAnswerNamesTheEndThatFailed -->

## The padded path probe

The MTU diagnostic can ask a live SA to measure its path with a padded
INFORMATIONAL exchange. The engine registers `probePeer` into the
`internal/core/ikeprobe` leaf at `init()`, beside the inventory snapshot, so
`internal/component/mtu/cmd` reaches it without importing the engine.

`probePeer` runs on the caller's goroutine and touches no SA state. It finds
the session by peer name (`lookupPeerSession`), refuses `sa-down` at once when
the session owns no established SA (`ownedSA` is nil), and otherwise sends the
request on `PeerSession.probeRequests`, an unbuffered channel `maintainSA`
receives on its select beside `stopCh` and `supersede`. Each request carries its
own reply channel, buffered 1, so the loop answers without blocking. The owner
loop is the only goroutine that builds under `sa.SKKeys` and advances
`sa.NextMsgID`, which is why the request crosses to it rather than being built
where it was asked.

`answerProbeRequest` (`probe.go`) answers on the loop. It refuses by name, before
anything is built, spending no message id and taking no window:

| Refusal | Condition |
|---------|-----------|
| `sa-down` | the SA is below `StateEstablished`, or has no send path or peer address |
| `rekey-pending` | `pendingRekey` holds the window |
| `rekey-held` | a TEMPORARY_FAILURE hold is in force (`ikeRekeyHoldUntil`, `childRekeyHoldUntil`) |
| `window-held` | a Delete, a DPD probe or an earlier path probe holds the window |
| `family` | the peer address is not IPv4 (the transport is `udp4`) |
| `target-moved` | the SA now sends to another address. The owner refuses before sending. If an outstanding request is retransmitted to the new address, its authenticated reply completes that exchange and its size is discarded for the original target |
| `size` | the size is above 3000, or below the smallest datagram the suite produces (a size off a CBC suite's 16-octet grid is sent at the grid point below it, and the answer names that size) |
| `send-failed` | the build or the write failed; nothing left the host and the window was handed back |
| `rekeyed` | the request left, then the peer rekeyed the IKE SA it left on (`maintainSA`, the `out.newSA` swap): the retired SA is forgotten with its window, so `retirePendingProbe` answers the probe with the size it sent and the MTU diagnostic asks that size again on the new SA (AC-10) |

Otherwise it runs the exchange in the order `sendDPD` uses: reserve the window,
build ONE INFORMATIONAL request whose one payload is a status Notify of the
private-use type `ZE_PATH_PROBE_PADDING` with its Notification Data sized so the
datagram is exactly the requested size, or the largest size at or below it a
CBC suite's grid reaches (the arithmetic is on
`docs/architecture/ike/ipsec-7-ikev2-engine.md`), send it through
`UDPTransport.SendDF` with the request's DF mode, advance the id, and arm the
window's retransmit slot with the same bytes. The probe's own state
(`PeerSession.pendingProbe`: id, size, the DF copy's path relative to outbound
ESP, whether a DF-clear copy went out, the reported MTU, the reply channel)
never touches `dpdState`. A fit returns that saved comparison with the size.

Three things end it:

| Event | Mechanism | Outcome |
|-------|-----------|---------|
| an authenticated response at the probe's id, no DF-clear copy sent | the `inboundInvalid` arm frees the window; `settleProbe` matches the id | `fits` |
| an authenticated response after a DF-clear copy | as above; the copy went out on the retransmit schedule (`serviceRequestRetransmit` sends a probe holder through `SendDF` with DF clear) or at once when the socket's `Refusals()` channel reported a router's Fragmentation Needed for this SA's peer (`handleSizeRefusal`, matched on the peer's address and port, never on the router). Every established SA's owner loop on that socket reads the one channel (`probeRefusals`), so a refusal is read by one of them: read by another SA's loop it is dropped there, and the DF-clear copy then leaves at the retransmit timer (500 ms) rather than at once | `too-big`, with the reported MTU |
| no response through the full budget | `serviceRequestWindow`, unchanged: `StateDead`, then the loop's teardown; `failPendingProbe` answers on the way out of `maintainSA`, whatever the exit | `sa-failed` |

A local EMSGSIZE from the first `SendDF` (the kernel's path cache refused the
DF copy) is not a failure: the DF-clear copy leaves at once and the answer
reads `too-big` with the cache's figure. A probe response never moves the peer
endpoint (`adoptAuthenticatedEndpoint` is not on that arm) and never credits
liveness. An unanswered probe fails the SA exactly as an unanswered Delete
does: a probe is an ordinary request under RFC 7296 Section 2.1, and the owner
rejected a probe-aware exit that would release the window and rewind the id
(owner ruling (a), 2026-09-16, spec-ike-padded-path-probe). What
keeps a diagnostic from taking a tunnel down is the MTU module: it probes only
at or below the ICMP figure and stops at the first size that stays silent.

Ze's own responder answers the padded request as it answers any INFORMATIONAL
it does not act on: `handleInformationalOwned` sends an empty response, and the
private-use type is in the wire registry, so `logIgnoredNotifies` writes no
line for it.

<!-- source: internal/component/ike/engine/established.go -- maintainSA, serviceRequestRetransmit, serviceRequestWindow -->
<!-- source: internal/component/ike/engine/msgid.go -- reserveRequestWindow, armRequestRetransmit, answerAuthenticatedResponse -->
<!-- source: internal/component/ike/engine/dpd.go -- sendDPD, dpdState -->
<!-- source: internal/component/ike/engine/probe.go -- probePeer, answerProbeRequest, settleProbe, handleSizeRefusal -->
<!-- source: internal/component/ike/engine/reconcile.go -- PeerSession.probeRequests -->
