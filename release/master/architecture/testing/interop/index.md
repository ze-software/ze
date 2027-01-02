# Interoperability Testing

Ze validates protocol correctness against production BGP daemons in two complementary ways:
live session interop tests (Docker containers running real daemons) and byte-level wire format
validation against ExaBGP (Ze's predecessor, a BGP implementation in Python).

For BGP terminology used in this document, see [BGP protocol](../../../features/bgp-protocol/index.md).

`ai/rules/interop-and-goal-validation.md` states when an interop test is owed.
This page is the infrastructure it is owed against.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec) | Refusing a pure-BGP or other unrelated interop suite because the host kernel lacks an unrelated enrolled capability (for example SRv6 forwarding patches); leaving a suite's unset `KernelCapabilities` to skip checks instead of failing closed to all capabilities; silently ignoring an unknown subsystem selector | plan/records/ruling-interop-scoped-kernel-capabilities.md | 2026-11-23 |
| End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal. Thomas approved “Approve exact wire allowances, full fixture comparison, and diagnostic matching for migration refusals.” and then said “Yes. Stop once we’ve seen the first route added back.” Applied together, those decisions require a failed historical verdict if a positive is still owed at restoration. The independent acknowledged case observes its full silence interval. | Completing with either End-of-RIB or the independent B announcement still owed, accepting an extra frame, or shortening the acknowledged case’s silence check | e5f81a992f, 64fdde8592 | 2026-11-30 |
| Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within #4”. | Changing the historical fixture to accept a lost first command or moving this repair outside #4 | ede0b9630d, 5844138922 | 2026-11-30 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Outside save mode the ExaBGP frame matcher returns at the first unexpected frame in a group. | internal/le/interoplab/bgp/exabgp_server.go matchExaBGPFrames, 9fb40426aa | verified: read the unmatched-frame branch after the keepalive and End-of-RIB exceptions | 2026-11-30 |
| In save mode the ExaBGP frame matcher counts an unexpected frame and continues reading the group. | internal/le/interoplab/bgp/exabgp_server.go matchExaBGPFrames, 9fb40426aa | verified: read the capturing-recorder branch and its continuation | 2026-11-30 |
| Before the repair, both the original 4.2 api-flow helper and a helper that waited for each of the same seven commands to be acknowledged made Ze repeat the 255.255.255.255/32 source-and-destination FlowSpec announcement. | test/exabgp-compat/old-4.2/etc/run/api-flow.run, test/exabgp-compat/old-4.2/api-flow.ci, internal/le/interoplab/bgp/exabgp_server.go matchExaBGPFrames | verified: the mock rejected the duplicate with three frames still owed on the original helper. The second helper waited for the FlowSpec End-of-RIB, received seven acknowledgements, and the mock rejected the same duplicate with one withdrawal still owed. | 2026-11-30 |
| In one ExaBGP 4.2.25 release run, the original api-flow helper executed three times before its seven-frame fixture passed. A separate extended observation counted six helper executions and fourteen frames before EOF. In the extended capture, frames 5 through 14 were five pairs of the original 63-byte withdrawal of A followed by its 76-byte reannouncement. | test/exabgp-compat/old-4.2/api-flow.ci, test/exabgp-compat/old-4.2/etc/run/api-flow.run at eda7420752 | verified: in session 2026-11-27-223303, capture reference-4.2.25-dp_d3_f_, counted successful helper execs in both 4.2.25 process traces. The original mock reported success. The extended capture contains fourteen frame lines (SHA-256 `78b4643d7ad48d03a201023e6db7630466669caa30d4c4aeb0a2ce863e602a33`), and the mock reported EOF while waiting for the extra sentinel. | 2026-11-30 |
| After the selected-writer repair, a single 4.2 api-flow helper that waited for each of the seven commands to be acknowledged produced five frames through the full omission interval: FlowSpec End-of-RIB, announcement of A, announcement of B, withdrawal of A and reannouncement of A. | test/exabgp-compat/old-4.2/api-flow.ci, test/exabgp-compat/old-4.2/etc/run/api-flow.run | verified: session 2026-11-27-223303, observation-vxa72u1m, seven command acknowledgements in one helper, five captured frames and successful mock completion | 2026-11-30 |
| With API 4 pinned at migration, one run of the original 4.2 api-flow helper announced A then B and later repeated withdrawals and announcements of A. In another native run, the first UPDATE after End-of-RIB announced B while A was still owed. With the version unset, Ze withdrew B while the withdrawal and reannouncement of A were still owed. | test/exabgp-compat/old-4.2/api-flow.ci, test/exabgp-compat/old-4.2/etc/run/api-flow.run, internal/exabgp/migration/migrate_bus.go resolveEndpointOnExit | verified: the original helper makes no withdrawal of B. The API-4 migrated configuration in observation-5pfa453y contained on-exit keep and the capture recorded ten additional withdrawal/announcement pairs. In job-historical-42-original-prefix-11f7b225.log the mock received the 255.255.255.255/32 flow while it still expected the port-3128 flow | 2026-11-30 |
| In a native run of the unmodified 4.2 api-flow helper, the first UPDATE after FlowSpec End-of-RIB announced B while the comparator was expecting A. All seven release records belong to one unordered group. | test/exabgp-compat/old-4.2/api-flow.ci, test/exabgp-compat/old-4.2/etc/run/api-flow.run | verified: job-historical-42-original-prefix-11f7b225.log shows the 255.255.255.255/32 UPDATE with four positives outstanding, including the expected port-3128 flow. The original fixture puts each raw line in sequence 1. | 2026-11-30 |
| The original 4.2 api-flow helper sleeps two seconds before its first command. It does not wait for the FlowSpec End-of-RIB. Ze’s initial synchronization sends its own marker independently of later process-originated routes. | test/exabgp-compat/old-4.2/etc/run/api-flow.run, internal/component/bgp/reactor/peer_initial_sync.go sendInitialRoutes | verified: read the sleep and command loop in the helper and the queue drain, forwarding wake and marker phase in the reactor | 2026-11-30 |
| The deciding RIB iterates a map when selecting distinct pending destination keys. The bridge dispatches the surviving FlowSpec commands serially, and an accepted origin waits for settlement for its key on the matching destination. | internal/component/bgp/plugins/rib/rib_selected_dispatch.go pendingItemsLocked, internal/component/bgp/plugins/rib/rib_selected_refresh.go itemsForKeysLocked, internal/exabgp/bridge/bridge_lines.go ScriptLines.dispatch, internal/component/bgp/plugins/rib/rib_origins.go originBarrier | verified: traced the source from destination.pending through the unsorted key iteration, synchronous dispatch of each command set and the origin settlement checks. No arrival order for the historical helper was inferred from the map. | 2026-11-30 |
| In round 36 of the native 4.2 repetition, the unchanged api-attributes-vpn helper’s first announcement was refused because its selector matched no peer, and the mock reported an outstanding VPN UPDATE. | test/exabgp-compat/old-4.2/api-attributes-vpn.ci, test/exabgp-compat/old-4.2/etc/api-attributes-vpn.conf, test/exabgp-compat/old-4.2/etc/run/api-attributes-vpn.run | verified: session 2026-11-27-223303, repetitions-old-4.2-h5g9sfc2/036.log lines 30 and 93. The log records the refusal and missing frame, but does not identify the installed participant-filter snapshot. | 2026-11-30 |
| The Ze BGP lab image installs tcpdump and GNU coreutils. The native capture helper runs tcpdump on eth0 under GNU timeout and checks its listening marker in the Ze container. | test/interop/Dockerfile.ze, internal/le/interoplab/bgp/check_packet_capture.go packetCapture.command and packetCapture.waitActivated | verified: read the image package list, the bounded GNU timeout and tcpdump invocation, and the activation probe that reads the Ze container’s capture log | 2026-11-30 |
| In BIRD 3's BGP Graceful Restart implementation, `bgp_handle_graceful_restart` decides per channel (a channel whose `gr_ready` is set starts a refresh cycle and keeps its routes, any other is flushed at once, and the timer is the peer's restart time clamped by configuration), `bgp_prepare_capabilities` lists a channel in the GR capability only when the channel is `gr_able` and sets the Restart flag only when the process is in `gr_recovery`, and the configuration default is `BGP_GR_AWARE`; per-channel `gr_able` derivation under `graceful restart on` and confirmation against the lab's pinned BIRD 3.4.1 remain to be verified before writing `bgp-gr-retention-bird`. | https://gitlab.nic.cz/labs/bird v3.4.0 proto/bgp/bgp.c bgp_handle_graceful_restart, https://gitlab.nic.cz/labs/bird v3.4.0 proto/bgp/bgp.c bgp_postconfig, https://gitlab.nic.cz/labs/bird v3.4.0 proto/bgp/packets.c bgp_prepare_capabilities, https://gitlab.nic.cz/labs/bird v3.4.0 proto/bgp/packets.c bgp_rx_end_mark, https://gitlab.nic.cz/labs/bird v3.4.0 proto/bgp/config.Y, test/interop/Dockerfile.bird | verified: read BIRD v3.4.1 at the commit `test/interop/Dockerfile.bird` pins, 55eefb619e3715984248fd2c0adddfa0ff2529c9: config.Y sets default gr_mode = BGP_GR_AWARE, `graceful restart on` sets BGP_GR_ABLE, and channel gr_able defaults to 0xff; bgp_postconfig derives undefined channel gr_able as (cf->gr_mode == BGP_GR_ABLE); bgp_prepare_capabilities advertises each gr_able channel and sets both BGP_GRF_RESTART and per-AF BGP_GRF_FORWARDING only when started in recovery mode (`-R`, p->p.gr_recovery); bgp_handle_graceful_restart keeps gr_ready channels and flushes non-gr_ready channels immediately; bgp_rx_end_mark unlocks channel GR recovery on End-of-RIB | 2026-12-03 |
| FRR 10.3.1 answers a 6-octet Label-Index TLV in a BGP Prefix-SID attribute with NOTIFICATION 3/5 (Attribute Length Error) on every family including IPv4 VPN, whereas RFC 8669 Section 3.1 requires ignoring Label-Index off labeled unicast; `bgp-prefix-sid-malformed-frr` therefore uses a valid SRv6 L3 Service TLV without Label-Index as its VPN control frame and proves the ignored-off-LU case in `test/plugin/prefixsid-malformed-receive.ci`. | test/interop/scenarios/bgp-prefix-sid-malformed-frr/inject.msg, 3ea95435e8, plan/journal/requirement-applied-outside-the-case-it-names.md | verified: observed in the 2026-10-20 Linux interop run on FRR 10.3.1 recorded in 3ea95435e8 and documented in inject.msg; whether FRR 10.7.1 retains this behavior is not separately asserted here | 2026-12-06 |
| In `bgp-labeled-withdraw-compatibility-frr`, FRR 10.7.1 logged `nexthop_set failed, local: 172.30.0.3:... remote: 172.30.0.2:179 update_if: (None) resetting connection - intf eth0` and sent NOTIFICATION FSM Error (5/0) on every `TCP_connection_open` because `address-family ipv6 vpn` was active on the IPv4 peer while `needsIPv6` (`prepare.go`) had provisioned an IPv4-only Docker bridge with no IPv6 address on `eth0`; adding `ipv6 route 2001:db8:9::9/128 fd00:1e:0::2` to `frr.conf` enables dual-stack underlay and resolves the VPNv6 next hop so the scenario passes live. | test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr/frr.conf, internal/le/interoplab/bgp/prepare.go needsIPv6, internal/le/interoplab/bgp/check_labeled_withdraw.go checkLabeledWithdrawCompatibility, plan/journal/session-never-establishes-with-the-peer.md | verified: captured FRR 10.7.1 debug stdout (`[P90Z5-FP0GJ][EC 33554461] nexthop_set failed ... intf eth0`, `%NOTIFICATION: sent to neighbor 172.30.0.2 5/0`), added dual-stack `ipv6 route 2001:db8:9::9/128 fd00:1e:0::2`, and observed `bgp-labeled-withdraw-compatibility-frr: pass (3m1s)` in Ze-kernel QEMU docker-lab | 2026-12-06 |
| `plugin/rfc2545-joint-subnet-frr` is a QEMU/Linux Go plugin fixture registered in `internal/test/fixture/register_rfc2545_joint_subnet_linux.go` (not a Docker interop scenario); `jointSubnetFRRAccount` selects `frr:<group>` and chowns `runtimeDir` when `frr` and `frrvty` exist on the system (falling back to `root:root` otherwise), `jointSubnetFRRCommand` separates `vtysh` stderr from JSON stdout, and `jointSubnetFRRZeConfig` uses RFC 8212 explicit policy, `rs-client true`, and local AS `65002` so `65001:7` stays an ordinary transitive completion marker; both `same-link` and `split-link` pass in FRR 10.7.1 on Ze's `7.3.0-ze` docker-host QEMU guest. | internal/test/fixture/register_rfc2545_joint_subnet_linux.go init, internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go jointSubnetFRRAccount and runJointSubnetFRR, internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_oracle_linux.go jointSubnetFRRZeConfig and jointSubnetFRRCommand, plan/journal/test-against-broken-path.md | verified: ran both `same-link` and `split-link` against `quay.io/frrouting/frr:10.7.1` on Ze's `7.3.0-ze` docker-host QEMU guest (`TOPOLOGY-PASSED` and `FRR-PASSED`, exit 0 on both cases) | 2026-12-06 |
| FRR 10.7.1 applies a neighbour's outbound route-map before its RFC 9494 Section 4.3 check, and sends a route whose COMMUNITIES carry LLGR_STALE only to a peer from which it received the LLGR capability. `community_gettoken` parses the keyword `llgr-stale`, so a route-map `set community llgr-stale` marks a route that FRR then sends to an LLGR-capable peer alone. | https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_route.c subgroup_announce_check, https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_community.c community_gettoken | verified: read `route_map_apply(ROUTE_MAP_OUT(filter), ...)` ahead of the `community_include(..., COMMUNITY_LLGR_STALE) && !CHECK_FLAG(peer->cap, PEER_CAP_LLGR_RCV)` return in subgroup_announce_check, and the `llgr-stale` token branch of community_gettoken | 2026-12-08 |
| FRR 10.7.1 sends the LLGR capability only in an OPEN that carries its GR capability, and sends the GR capability only while the neighbour holds the graceful-restart or the helper flag, which `bgp_peer_gr_flags_update` sets from the neighbour's GR mode. A neighbour in FRR's default helper mode therefore advertises LLGR (stale time `bgp long-lived-graceful-restart stale-time`, default `BGP_DEFAULT_LLGR_STALE_TIME`), and one whose GR mode carries neither state advertises neither capability. | https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_open.c bgp_peer_send_gr_capability and bgp_peer_send_llgr_capability, https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_fsm.c bgp_peer_gr_flags_update | verified: bgp_peer_send_gr_capability returns unless PEER_FLAG_GRACEFUL_RESTART or PEER_FLAG_GRACEFUL_RESTART_HELPER is set and then sets PEER_CAP_RESTART_ADV; bgp_peer_send_llgr_capability returns while PEER_CAP_RESTART_ADV is unset; bgp_peer_gr_flags_update sets each flag only from its new-state bit. Which GR mode `neighbor <x> graceful-restart-disable` selects is not re-read here: a scenario relying on it checks FRR's own neighbour JSON before reading routes | 2026-12-08 |
| FRR 10.7.1 route selection makes a path whose COMMUNITIES carry LLGR_STALE lose to any path without it, before every other comparison and whatever capability its sender exchanged. | https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_route.c bgp_path_info_cmp | verified: read the two `community_include(..., COMMUNITY_LLGR_STALE)` returns at the head of the attribute comparisons | 2026-12-08 |
| FRR 10.7.1 prints LLGR_STALE as `llgr-stale` (JSON community list entry `llgrStale`) and NO_EXPORT as `no-export` (JSON list entry `noExport`). | https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_community.c community_com2str | verified: read the COMMUNITY_LLGR_STALE and COMMUNITY_NO_EXPORT cases and their json_object_new_string values | 2026-12-08 |
| FRR 10.7.1's hard `clear bgp <neighbor>` sends an Established neighbour NOTIFICATION Cease subcode Administrative Reset, one for each active address family, which becomes a Hard Reset only when the RFC 8538 N bit was exchanged in both directions and `bgp hard-administrative-reset` is on, its default. | https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_vty.c (the BGP_CLEAR_SOFT_NONE branches calling peer_clear), https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgpd.c peer_clear, https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_packet.c bgp_notify_send_hard_reset and bgp_has_graceful_restart_notification | verified: read the three peer_clear calls under `stype == BGP_CLEAR_SOFT_NONE`, the `bgp_notify_send(..., BGP_NOTIFY_CEASE, BGP_NOTIFY_CEASE_ADMIN_RESET)` in peer_clear, and the N-bit test that returns false before any subcode is judged | 2026-12-08 |
| FRR 10.7.1 adds no AS of its own to the AS_PATH it sends a neighbor configured `route-server-client` in that address family. It treats a relay as transparent only when both the source and the destination neighbor carry the flag, which keeps the community filter, the MED removal and the next-hop rewrite off. The outbound route-map still runs toward such a neighbor, and `set as-path prepend` writes its ASNs in front of the path. | https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_attr.c bgp_packet_attribute, https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_route.c subgroup_announce_check, https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_routemap.c route_set_aspath_prepend | verified: read the `!CHECK_FLAG(peer->af_flags[afi][safi], PEER_FLAG_RSERVER_CLIENT)` term guarding every local-AS `aspath_add_seq` in bgp_packet_attribute, the `transparent` computation from both peers' flags and its uses in subgroup_announce_check (community filter, MED removal, next-hop handling), the `route_map_apply(ROUTE_MAP_OUT(filter), ...)` call that no transparency test gates, and the `aspath_prepend` call in route_set_aspath_prepend. Not yet observed in a lab run | 2026-12-11 |
| FRR 10.7.1 starts every neighbour's received Role at ROLE_UNDEFINED, changes it only on a received Role capability, and prints it in `show bgp neighbor <x> json` as `remoteRole`, with `undefined` for no Role. | https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgpd.c peer_new and bgp_get_name_by_role, https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_open.c bgp_capability_role, https://github.com/FRRouting/frr frr-10.7.1 (5481ece12b) bgpd/bgp_vty.c (the `remoteRole` key in the neighbour show) | verified: read `peer->remote_role = ROLE_UNDEFINED` in peer_new, `peer->remote_role = role` in bgp_capability_role, the ROLE_UNDEFINED case returning "undefined", and the json_object_string_add of `remoteRole` | 2026-12-11 |
| nginx 1.30.9 static delivery emits a strong quoted `ETag` (`"%xT-%xO"` from mtime and file size via `ngx_http_set_etag` when `etag on`) alongside `Last-Modified`, and `ngx_http_not_modified_header_filter` returns `304 Not Modified` only when both `ngx_http_test_if_match` (`If-None-Match`) and `ngx_http_test_if_modified` (`If-Modified-Since` under `NGX_HTTP_IMS_EXACT` when `if_modified_since exact`) match; changing both file size and mtime produces a `200` with new validators, and `log_format ... escape=json` exposes `$http_if_none_match`, `$http_if_modified_since`, `$sent_http_etag`, and `$sent_http_last_modified` (via `ngx_http_variable_sent_last_modified`). | https://github.com/nginx/nginx release-1.30.9 src/http/ngx_http_core_module.c, https://github.com/nginx/nginx release-1.30.9 src/http/modules/ngx_http_not_modified_filter_module.c, https://github.com/nginx/nginx release-1.30.9 src/http/ngx_http_variables.c, test/interop/Dockerfile.nginx, test/interop/scenarios/address-group-url-nginx/nginx.conf | verified: checked nginx 1.30.9 stable release (`nginx:1.30.9-alpine`) and verified live via `INTEROP_SCENARIO=address-group-url-nginx ./le test integration interop` (200 ETag+Last-Modified, 304 conditional match, 200 replacement, nftables set swap) | 2026-12-15 |
| freeRouter at the lab's pin numbers the OSPFv3 Prefix-SID and Adj-SID sub-TLVs 2, where RFC 8666 Sections 6 and 7.1 assign 4 and 5. It keeps legacy LSAs for SPF and reads SIDs from E-Intra-Area-Prefix-LSAs, and it has no Adj-SID reader. | https://github.com/mc36/freeRtr e7ba334378 src/org/freertr/rtr/rtrOspfSr.java putPref getPref putAdj, https://github.com/mc36/freeRtr e7ba334378 src/org/freertr/rtr/rtrOspf6area.java createErtrLsa createEprfLsas calculateSpf | verified: read the two type constants, their writers and their one reader, and the LSA types calculateSpf takes connections, prefixes and SIDs from. The adjacency with Ze is not yet observed in a lab run | 2026-12-18 |
| freeRouter's `ping` drops the console input that waits. `doPing` calls `need2stop` before each echo, which reads every waiting octet, acts on ctrl+c, ctrl+q and ctrl+x alone, and discards the rest, so an `exit` sent together with the `ping` never reaches the prompt. A `show` leaves that input alone. | https://github.com/mc36/freeRtr 282dd27806 src/org/freertr/user/userExec.java doPing need2stop | verified: read need2stop and its calls. In the CI run of 2026-12-18 the ping was answered and the prompt came back, with no `exit` echoed after it | 2026-12-18 |
| FRR 10.7.1 sends label 3 (Implicit NULL) for a labeled-unicast prefix it originates with `network`, an aggregate or redistribution, in both address families. The Explicit NULL setting of a family gives 0 or 2 instead, and a neighbor whose next hop FRR leaves unchanged is not sent the local label. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_lu_need_null_label bgp_lu_handle_label_allocation, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_label.c bgp_adv_label | verified: the review of the Implicit NULL change read the label choice, its storage as the local label, and the label the UPDATE carries, at the tag; not observed in a run | 2026-12-22 |
| FRR 10.7.1 lists address families in the Graceful Restart capability only for a neighbor in restart mode (`bgp graceful-restart`). It sets their Forwarding State bit in an OPEN when both of these hold: its restart window is open, and `bgpd` was started with `-K` or holds `bgp graceful-restart preserve-fw-state`. The window is open while its startup timer runs, which is 120 seconds from the creation of the BGP instance whatever `restart-time` says, or while a start with `-K` is not complete. `debug bgp graceful-restart` logs each bit it sends as `... F-bit SET for IPv4 Unicast`. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_peer_send_gr_capability, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h bgp_gr_is_forwarding_preserved, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c bgp_create | verified: read the PEER_FLAG_GRACEFUL_RESTART test around the family loop, the t_startup test in bgp_gr_is_forwarding_preserved, and the timer bgp_create starts before bgp_global_gr_init applies a configured restart time. The log line with the bit set was seen in the lab run of bgp-gr-dynamic-member-as-change-frr | 2026-12-19 |
| FRR 10.7.1 sends no End-of-RIB when the BGP instance holds the hidden statement `bgp graceful-restart disable-eor`. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h BGP_SEND_EOR, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_graceful_restart_disable_eor | verified: read the BGP_FLAG_GR_DISABLE_EOR term of the macro and its one use, before the marker is built in bgpd/bgp_packet.c. Ze counted no End-of-RIB from FRR in the lab run of bgp-gr-dynamic-member-as-change-frr | 2026-12-19 |
| CNCF Distribution `v3.1.4` (`fc2200e74c2adf7378c96147770e1c13f1fb286f`) builds as a static `CGO_ENABLED=0` Go binary from `./cmd/registry`, supports `htpasswd` Basic authentication reading bcrypt hashes only and emitting `WWW-Authenticate: Basic realm=%q`, sets `Content-Type`, `Content-Length`, `Docker-Content-Digest`, and `Etag` on manifest `GET`/`HEAD`, and serves blobs through `blobServer.ServeBlob` (redirecting when `bs.redirect` and `driver.RedirectURL` return a URL). | https://github.com/distribution/distribution fc2200e74c2adf7378c96147770e1c13f1fb286f Dockerfile, https://github.com/distribution/distribution fc2200e74c2adf7378c96147770e1c13f1fb286f registry/auth/htpasswd/access.go newAccessController and challenge.SetHeaders, https://github.com/distribution/distribution fc2200e74c2adf7378c96147770e1c13f1fb286f registry/auth/htpasswd/htpasswd.go htpasswd, https://github.com/distribution/distribution fc2200e74c2adf7378c96147770e1c13f1fb286f registry/handlers/manifests.go manifestHandler.GetManifest, https://github.com/distribution/distribution fc2200e74c2adf7378c96147770e1c13f1fb286f registry/storage/blobserver.go blobServer.ServeBlob | verified: fetched and read those five files at commit `fc2200e74c2adf7378c96147770e1c13f1fb286f` (tag `v3.1.4`, released 2026-12-08) and observed live container runs on 2026-12-21 via `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` (plain HTTP `:5000`, non-root `65532:65532`, anonymous + bcrypt `htpasswd` Basic auth, Redis multi-layer pull) | 2026-12-21 |
| FRR 10.7.1 prints the FSM state of the configured neighbor as `bgpState` in `show bgp neighbors <x> json`, under the neighbor's address: `Established` when the session is up, otherwise `Idle`, `Connect`, `Active`, `OpenSent`, `OpenConfirm` or, while a lost session's routes are removed, `Clearing`. A neighbor under `shutdown` settles in `Idle`. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_show_peer_status, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_show_peer, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_debug.c bgp_status_msg, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c FSM | verified: read the function that writes the key, the name table it reads and the state table. The name table also holds `Deleted` | 2026-12-22 |
| BIRD 3.4.1 prints `BGP state:` in `show protocols all <name>` for a protocol in any state: `Established` when the session is up, `Down` for a disabled protocol, and otherwise `Idle`, `Connect`, `Active`, `OpenSent`, `OpenConfirm`, `Close`, `Flush` or `Passive`. It prints the further advanced of the incoming and the outgoing connection and ranks `Close` above `Established`, so a second connection that is closing hides an established one until it is gone. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_state_dsc, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_show_proto_info, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c proto_cmd_show | verified: read the three functions and the state name table at commit 55eefb619e | 2026-12-22 |
| BIRD 3.4.1 runs two BGP protocols to the same neighbor address at the same time when each has its own `local` address. Each binds the socket it dials with to its own address, and an incoming connection goes to the protocol whose local address it was sent to. Two such protocols where one names no local address, or both name the same one, exclude each other: the second waits for the lock. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/locks.c olock_same, https://gitlab.nic.cz/labs/bird v3.4.1 lib/ip.h ipa_equal_wildcard, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_start, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_connect, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_find_listen, https://gitlab.nic.cz/labs/bird v3.4.1 sysdep/unix/io.c sk_open | verified: read the lock key bgp_start builds and its comparison, the source address bgp_connect sets, the bind in sk_open and the local address test of bgp_find_listen at commit 55eefb619e | 2026-12-22 |
| FRR 10.7.1 accepts `neighbor <x> timers 1 4` and puts 4 in the Hold Time field of its OPEN. It refuses a hold time of 1 or 2. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_timers_set, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c neighbor_timers, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_open_send, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_open_make | verified: read the range check and followed the configured value to the OPEN it builds | 2026-12-22 |
| BIRD 3.4.1 accepts `hold time 4` with `keepalive time 1` and puts 4 in the Hold Time field of its OPEN. It refuses a hold time of 1 or 2. Until the other side's OPEN arrives it runs `startup hold time` instead, 240 seconds by default. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y bgp_proto, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_postconfig, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_create_open, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_send_open | verified: read the grammar's range checks, the comparisons of bgp_postconfig and the field bgp_create_open writes at commit 55eefb619e | 2026-12-22 |
| FRR 10.7.1 accepts a TCP connection from a neighbor under `shutdown` and closes it at once, with no BGP message, and does not dial that neighbor. After `no neighbor <x> shutdown` it dials when its start timer expires, 1 second later. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_accept, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_timer_set, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h BGP_PEER_START_SUPPRESSED, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_flag_modify_action | verified: read the shutdown test of bgp_accept, the Idle arm of bgp_timer_set, which starts no timer for a suppressed neighbor, and the reset of the start timer value when the flag is removed | 2026-12-22 |
| BIRD 3.4.1 keeps the listen request of a disabled BGP protocol. A connection for it that reaches an open listening socket is accepted and closed at once, with no BGP message, and the protocol does not dial. The socket stays open once one of the protocols sharing it has started. After `enable` the protocol dials when its connect delay time expires. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_init, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_incoming_connection_single, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_listen_start, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_listen_unregister, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_decision, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_startup, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c proto_cmd_enable | verified: read the registration in bgp_init, the protocol state test that rejects the connection, the only function that closes the shared socket, and the paths to bgp_active, the one function that schedules a dial, at commit 55eefb619e | 2026-12-22 |
| FRR 10.7.1 sends an End-of-RIB for each negotiated family after its first routes, also to a neighbor that sent no Graceful Restart capability. It holds the marker while the timer that delays the first announcement runs and while an announcement waits to be sent. One start is an exception: in restart mode but started without `-K`, the marker can leave before the first routes (the row of 2026-12-29 on that start). | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_generate_updgrp_packets, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_io.c bgp_process_writes, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp_adv.c subgroup_announce_all, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp_adv.c subgroup_coalesce_timer, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_routeadv_timer | verified: read the conditions in front of the marker, none of which reads the neighbor's capability. That capability only decides one of the ways the packet generator is run again, and bgp_process_writes runs it again after each write that empties the queue | 2026-12-22 |
| BIRD 3.4.1 sends an End-of-RIB for each negotiated channel after its first routes, also to a neighbor that sent no Graceful Restart capability. Only its own `graceful restart off` stops it, and the default is `aware`. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_conn_enter_established_state, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_export_fed, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_fire_tx, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y gr_mode | verified: read the test of the local mode that arms the marker, the end of the first feed that makes it due, and the sender, which writes it only when no UPDATE is left, at commit 55eefb619e | 2026-12-22 |
| FRR 10.7.1 defers route selection for 120 seconds by default (`bgp graceful-restart select-defer-time`), once it is in restart mode (`bgp graceful-restart`, or `graceful-restart` on a neighbor). The default helper mode defers nothing. It is one timer per family. A cold start in restart mode waits too. It ends early when every awaited peer sent End-of-RIB; a peer that never comes up is awaited to the end, and a peer that came up and went down again is not. Nor is a peer whose session is up and whose OPEN had the Restart State bit, or no Graceful Restart capability. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_unshut_after_cfg and bgp_global_gr_init, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_gr_check_all_eors and bgp_graceful_deferral_timer_expire | verified: read at commit f8c0b08dcb. Nothing was run | 2026-12-22 |
| BIRD 3.4.1 waits up to 240 seconds by default after a restart (`graceful restart wait`), with one timer for the whole daemon, and only when it was started with `-R`. It holds its exports and not its selection. A configured peer that never comes up holds the whole wait. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/protocol.h, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c graceful_restart_init and graceful_recovery_timeout, https://gitlab.nic.cz/labs/bird v3.4.1 sysdep/unix/main.c | verified: read at commit 55eefb619e. Nothing was run | 2026-12-22 |
| Neither FRR 10.7.1 nor BIRD 3.4.1 detects that its BGP restarted. FRR sets the Restart State bit for the first 120 seconds after any start, a first start and a crash included, and after a start with `-K` until the restart is complete. BIRD sets it only while it recovers from a start with `-R`. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_peer_send_gr_capability, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c bgp_create, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_prepare_capabilities, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c | verified: read at commits f8c0b08dcb and 55eefb619e. Neither reads a saved marker. Nothing was run | 2026-12-22 |
| FRR 10.7.1 sets the Forwarding State bit of the LLGR capability (code 71) for every active family, always. BIRD 3.4.1 sets it, as it sets the bit of code 64, for each channel with full restart enabled and only while it recovers from a start with `-R`. Neither asks the kernel before it sets either bit. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_peer_send_llgr_capability, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h bgp_gr_is_forwarding_preserved, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_prepare_capabilities | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-22 |
| When a restarted neighbor is back, FRR 10.7.1 and BIRD 3.4.1 judge its preserved forwarding from code 64 alone, for the long-lived families too. A family that code 64 does not list, or lists with the Forwarding State bit clear, loses its stale routes at once. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_peer_process_gr_cap_clear_stale, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c | verified: read at commits f8c0b08dcb and 55eefb619e, where FRR stores the flags of code 71 and never reads them, and BIRD tests `rem->gr_af_flags`. Nothing was run | 2026-12-22 |
| As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time. For plain graceful restart, no timer was found in BIRD that ends the stale routes once the session is back. Its long-lived stale timer does go on after the return (the row of 2026-12-30 on that timer). | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_stop and bgp_peer_process_gr_cap_clear_stale, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_handle_graceful_restart | verified: read at commits f8c0b08dcb and 55eefb619e. That BIRD keeps plain stale routes without limit is inferred from the absence of a timer; a neighbor that never sends End-of-RIB in a lab run would settle it | 2026-12-22 |
| FRR 10.7.1 cuts a received long-lived stale time to its own `bgp long-lived-graceful-restart stale-time`, one value per BGP instance, which it also advertises. The default is 0, so by default it keeps no route past the Restart Time. BIRD 3.4.1 cuts it to `max long lived stale time`, which is set apart from the time it advertises and has no limit by default. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_capability_llgr, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-22 |
| A ROUTE-REFRESH from a neighbor with enhanced route refresh, received before the End-of-RIB is sent: FRR 10.7.1 remembers it and sends BoRR and the whole table after its End-of-RIB; BIRD 3.4.1 drops it, and the neighbor still gets the initial table. From a neighbor without enhanced route refresh, both send the table again at once. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive and bgp_process_pending_refresh, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_begin_route_refresh | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-22 |
| FRR 10.7.1 started with `-K` sends its End-of-RIB after the routes of the deferred selection. The marker needs an empty advertisement queue and a restart that is complete in every BGP instance. Until then no UPDATE leaves for any neighbor. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_process_main_one and bgp_do_deferred_path_selection and bgp_process_gr_deferral_complete, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h BGP_SEND_EOR and bgp_update_gr_completion, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_generate_updgrp_packets | verified: read the hold, the queueing of the selected routes and the test of the empty queue. Nothing was run | 2026-12-29 |
| FRR 10.7.1 in restart mode but started without `-K` also defers route selection, and nothing ties its End-of-RIB to that deferral. A neighbor can get the marker before the routes. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_main.c main, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_unshut_after_cfg, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h bgp_in_graceful_restart and BGP_SEND_EOR | unverified: only `-K` sets the flag that both holds of the marker test. A capture of a start without it would settle it | 2026-12-29 |
| BIRD 3.4.1 sends its End-of-RIB after the feed of the table, when nothing is queued for the channel. After a restart, the feed to a neighbor whose exports it holds starts when the recovery ends. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c graceful_recovery_done and channel_start_export, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-export.c rt_export_get, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_export_fed, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_create_update and bgp_fire_tx | verified: read the chain from the end of the recovery to the sender. Nothing was run | 2026-12-29 |
| While it recovers from a restart, BIRD 3.4.1 holds its exports only toward a neighbor that supports graceful restart and did not set its Restart State bit. Any other neighbor gets the table as it stands, then the End-of-RIB. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_conn_enter_established_state, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c channel_set_state | verified: read the condition. The order toward the other neighbors is inferred from the row above. Nothing was run | 2026-12-29 |
| A neighbor that comes up after the route selection deferral of a restarted router ended gets the selected table and then the End-of-RIB, from FRR 10.7.1 and from BIRD 3.4.1. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_establish and gr_path_select_deferral_applicable, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp.c update_group_adjust_peer, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_peer_send_gr_capability, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c graceful_recovery_done, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_prepare_capabilities, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_send_open and bgp_conn_enter_established_state | verified: read both paths. Nothing was run | 2026-12-29 |
| No time limit was found in FRR 10.7.1 or BIRD 3.4.1 after which the End-of-RIB leaves before the queued routes. The limit is on the session, which ends when no message could be written for twice the hold time. A slow neighbor that goes on reading gets the marker late. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_packet_add and bgp_generate_updgrp_packets, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_io.c bgp_write, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_open and bgp_send and bgp_tx and bgp_fire_tx, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_send_hold_timeout, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y send_hold_time | verified: read the send conditions and both session limits. The absence holds for these paths, not for the whole source tree. Nothing was run | 2026-12-29 |
| As helpers, FRR 10.7.1 and BIRD 3.4.1 act on an End-of-RIB whether or not a route came before it: the stale routes that are left go. Later routes are ordinary updates, so a prefix with no other path can be lost in between. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_update_receive_eor, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_clear_stale_route, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_end_mark, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_graceful_restart_done, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c rt_refresh_end | verified: neither tests whether it received routes. The gap is inferred. Nothing was run | 2026-12-29 |
| tac_plus-ng looks a TCP client up by its source address among the networks that the `address` statements of the `host` and `device` entries list, and rejects the connection with "host unknown" when none matches. An entry whose only `address` is one address therefore admits that source alone. | https://github.com/MarcJHuber/event-driven-servers 5e846d213bcf95e09272ca09a3b6aff56fcead03 tac_plus-ng/config.c parse_host_attr and add_host, https://github.com/MarcJHuber/event-driven-servers 5e846d213bcf95e09272ca09a3b6aff56fcead03 tac_plus-ng/main.c accept_control_common | verified: read at the commit that `test/interop-tacacs/Dockerfile.tacplusng` pins, through extracts of the fetched files, not run | 2026-12-22 |
| strongSwan 6.1.0 parses hyphen-separated proposal strings into `PROTO_IKE` via `proposal_create_from_string` and `add_string_algo`; `check_proposal` removes only `KE_NONE` on `PROTO_IKE`, touches `EXTENDED_SEQUENCE_NUMBERS` only on `PROTO_AH` and `PROTO_ESP`, and `set_from_proposal_v2` calls `encode_transforms_v2` for `EXTENDED_SEQUENCE_NUMBERS` unconditionally, so an IKE `proposals` string ending in `-esn` encodes Transform Type 5 (`EXTENDED_SEQUENCE_NUMBERS`) onto `IKE_SA_INIT`. | test/interop-ipsec/Dockerfile.strongswan, https://github.com/strongswan/strongswan 6.1.0 src/libstrongswan/crypto/proposal/proposal.c proposal_create_from_string and add_string_algo and check_proposal, https://github.com/strongswan/strongswan 6.1.0 src/libcharon/encoding/payloads/proposal_substructure.c proposal_substructure_create_from_proposal_v2 and set_from_proposal_v2 and encode_transforms_v2 | verified: read those six functions in the pinned strongSwan 6.1.0 source and observed live on Rex Claude (`IPSEC_INTEROP_SCENARIO=ike-proposal-esn-refused ./le test integration interop-ipsec` on 569d927926: `ze-esn-only` drew `NO_PROPOSAL_CHOSEN` with Ze `ErrTransformTypeNotUnderstood`, `ze-esn-fallback` established Proposal 2 and passed ESP traffic, 21s PASS) | 2026-12-27 |
| When a prefix has a stale route retained from a restarting source and its other source withdraws, FRR 10.7.1 and BIRD 3.4.1 select the retained route and advertise it to the client. The client gets no withdrawal, provided that the next hop still resolves and the export policy accepts the route. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_clear_route_node and clearing_clear_one_pi and bgp_best_selection and bgp_rib_remove and subgroup_announce_check, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_handle_graceful_restart, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c rte_recalculate | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-28 |
| A plain stale route (graceful restart, no LLGR_STALE) competes as an equal. BIRD 3.4.1 selection does not test plain staleness at all. FRR 10.7.1 tests it only at its last tie-break, the neighbor address, where the stale route loses. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_path_info_cmp, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c rte_better, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/attrs.c bgp_rte_better | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-28 |
| When the routes of a source enter the long-lived period, FRR 10.7.1 and BIRD 3.4.1 attach LLGR_STALE and run route selection again for each prefix. A fresh route of another source then wins before local preference is compared, and the client moves to it if export policy accepts it. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_graceful_restart_timer_expire and bgp_set_llgr_stale, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_process_internal and bgp_path_info_cmp, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_graceful_restart_timeout, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/attrs.c bgp_rte_modify_stale and bgp_rte_better | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-28 |
| When a restarted source is back but has sent neither the prefix nor End-of-RIB, FRR 10.7.1 and BIRD 3.4.1 still use its retained route: if the other source withdraws, the client gets the retained route. The condition is that the new OPEN of the source lists the family in code 64 with the Forwarding State bit set. Otherwise the stale routes are removed when the session is established, and the client gets a withdrawal. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_establish and bgp_peer_process_gr_cap_clear_stale, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_update_receive_eor, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_conn_enter_established_state, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_end_mark | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-28 |
| When the selected route carries LLGR_STALE, FRR 10.7.1 and BIRD 3.4.1 do not advertise it to a client that did not advertise the LLGR capability, and withdraw the prefix if that client held it. FRR does the same for a route server client. BIRD does it only while it interprets well-known communities on that session. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c subgroup_announce_check and subgroup_process_announce_selected, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/attrs.c bgp_preexport, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c rt_notify_basic | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-28 |
| FRR 10.7.1 marks a stale path in `show bgp ipv4 unicast json` with the boolean `stale`, always `true`, directly in the path object. The key is absent when the path is not stale. A path being removed has `removed` instead. Enhanced route refresh sets the same mark, so `stale` alone does not prove a graceful restart. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c route_vty_short_status_out and bgp_set_stale_route | verified: read at commit f8c0b08dcb. Nothing was run | 2026-12-30 |
| In FRR 10.7.1's `show bgp ipv4 unicast json`, `peerId` is a string directly in each path object: the neighbor's address, not its router ID. It comes from the address stored on the neighbor's connection, not from the session state. In `json detail`, `peerId` is inside the path's `peer` object, and `stale` stays in the path object. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c route_vty_out and route_vty_out_detail | verified: read at commit f8c0b08dcb. That the address stays while the neighbor is down is inferred: no reset on session loss was found | 2026-12-30 |
| FRR 10.7.1 still lists retained routes while the neighbor is down. The command walks the table and has no test of session state or staleness. Retention sets the stale flag and leaves the path in the table, and `valid` and `bestpath` can still be present. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_show_table and bgp_clear_route_node and clearing_clear_one_pi | verified: read at commit f8c0b08dcb the walk and the marking. That `valid` and `bestpath` stay is inferred | 2026-12-30 |
| The FRR 10.7.1 table text prints `S` where a valid path has `*`, so a selected stale path starts `S>`. The legend says `S Stale`. The detail text adds `, (stale)`. While the restart timer runs it also prints `Time until Graceful Restart stale route deleted: <seconds>` (JSON `gracefulRestartSecondsRemaining`). | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c route_vty_short_status_out and route_vty_out_detail, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.h BGP_SHOW_SCODE_HEADER | verified: read at commit f8c0b08dcb. Nothing was run | 2026-12-30 |
| FRR 10.7.1 clears the mark from a path when the neighbor announces that path again, with the same or with changed attributes, without waiting for End-of-RIB. End-of-RIB removes the paths still marked; it does not unmark them. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_update and bgp_clear_stale_route, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_update_receive_eor | verified: read at commit f8c0b08dcb both update branches. Nothing was run | 2026-12-30 |
| BIRD 3.4.1 prints no mark for a route that is stale only through Graceful Restart: its `show route` line stays as before the loss. The `s` after the preference, as in `(100s)`, means only that the route carries the LLGR_STALE community. It therefore appears in the long-lived period, or on a route received with that community. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/attrs.c bgp_get_route_info and rte_stale and bgp_rte_modify_stale, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-show.c rt_show_rte | verified: read at commit 55eefb619e. Nothing was run | 2026-12-30 |
| `show route all` in BIRD 3.4.1 prints `Internal route handling values: <n>L <n>G <n>S id <n>`. The `S` number is the refresh cycle in which the route was last received, not a stale flag. The loss of the session starts a new cycle but leaves the number on retained routes. The current cycle is not printed there, so one output cannot show staleness. `v2 attributes` in the CLI options hides the line. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-show.c rt_show_rte, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c rt_refresh_begin and rte_update, https://gitlab.nic.cz/labs/bird v3.4.1 sysdep/unix/config.Y cli_opts_block | verified: read at commit 55eefb619e. Nothing was run | 2026-12-30 |
| BIRD 3.4.1 still lists retained routes while the protocol waits for its restarting neighbor, and `show route protocol <name>` still selects them. The protocol goes back to its start state, which pauses exports and keeps imports. The filter compares the owner of the route and does not test the protocol state. A protocol that is really stopped (disabled, or restart time expired without LLGR) has its routes flushed. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_handle_graceful_restart and bgp_graceful_restart_timeout, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c proto_notify_state and channel_do_pause and channel_do_stop, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-show.c rt_show_net, https://gitlab.nic.cz/labs/bird v3.4.1 nest/config.Y r_args | verified: read at commit 55eefb619e. The listing is inferred from this chain. Nothing was run | 2026-12-30 |
| `show protocols all <name>` in BIRD 3.4.1 shows the retention state: `Neighbor graceful restart active` while a channel is in it, `Restart timer:` while waiting, and per channel `Neighbor GR:` with `None`, `Regular` or `Long-lived`. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_show_proto_info and bgp_gr_states | verified: read at commit 55eefb619e. Nothing was run | 2026-12-30 |
| In BIRD 3.4.1 a retained route stops being stale when the neighbor announces it again. An identical route only gets the new `S` number; a changed one replaces it. A printed `s` goes at that point, unless the new route itself carries LLGR_STALE. End-of-RIB ends the cycle, and the routes not announced again are then removed by a scheduled prune, so shortly after the marker. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c rte_recalculate and rt_refresh_end, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_end_mark, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_graceful_restart_done | verified: read at commit 55eefb619e. The disappearance of `s` is inferred. Nothing was run | 2026-12-30 |
| FRR 10.7.1 prints the bits it read in the last OPEN of a neighbor in `show bgp neighbor <x> json`, under `gracefulRestartInfo`: `rBit` for the Restart State bit, and `fBit` under `ipv4Unicast` for the Forwarding State bit. Both are booleans, printed when clear too. A configured family that code 64 did not list is printed with `fBit` false as well (the row of 2026-12-30 on `addressFamiliesByPeer`). | internal/le/interoplab/bgp/check_gr_restart_state_predicate.go grStateFRRFlags | verified: seen in the recorded lab runs of bgp-gr-restart-marker-order-frr of 2026-12-30, both bits set after the restart of Ze, and of bgp-llgr-stale-received-frr, both clear | 2026-12-30 |
| BIRD 3.4.1 prints them in `show protocols all <name>` while the session is up, under `Neighbor capabilities` and there under `Graceful restart`: the line `Restart recovery` only when the Restart State bit is set, and behind `AF preserved:` the families with the Forwarding State bit. `Local capabilities` has a block of the same form for BIRD itself. | internal/le/interoplab/bgp/check_gr_restart_state_predicate.go grStateBIRDFlags | verified: seen in the recorded lab run of bgp-gr-restart-marker-order-bird of 2026-12-30, before and after the restart of Ze. The local block was seen without these lines, so its form after a start with `-R` is inferred | 2026-12-30 |
| FRR 10.7.1 in route selection deferral stops waiting for a neighbor as soon as the session with it is Established, when the neighbor's OPEN had the Restart State bit. It does the same for a neighbor that sent no Graceful Restart capability. It still waits for its other neighbors in restart mode, one that never came up included. When none is left, the selection runs at once, and with it the UPDATEs and the End-of-RIB leave. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_gr_process_peer_status_change and bgp_gr_process_peer_up_ignore and bgp_gr_check_all_eors and bgp_gr_check_path_select, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_process_gr_deferral_complete | verified: read at commit f8c0b08dcb the PEER_CAP_GRACEFUL_RESTART_R_BIT_RCV test and the path from it to the end of the deferral. Nothing was run | 2026-12-30 |
| FRR 10.7.1 accepts `bgp graceful-restart select-defer-time` from 0 to 3600, so 180 and 360 too. It compares the value with neither `stalepath-time` (1 to 4095) nor `restart-time` (0 to 4095). 0 sets a flag that disables the deferral. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_graceful_restart_select_defer_time and bgp_graceful_restart_stalepath_time and bgp_graceful_restart_restart_time | verified: read at commit f8c0b08dcb the three command definitions, whose bodies store the value with no comparison. What the flag of 0 does was not followed. Nothing was run | 2026-12-30 |
| `bgpd -K` in FRR 10.7.1 does not depend on how zebra was started. The option sets one flag inside bgpd, and that flag drives the Restart State bit, the Forwarding State bit and the hold on UPDATEs. No answer of zebra is awaited. A zebra without `-K` only sweeps the old kernel routes at its own start instead of waiting for bgpd. | https://github.com/FRRouting/frr frr-10.7.1 lib/libfrr.c (the `K` option), https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_main.c main, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_peer_send_gr_capability, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_zebra_update, https://github.com/FRRouting/frr frr-10.7.1 zebra/main.c, https://github.com/FRRouting/frr frr-10.7.1 tools/frrcommon.sh.in | verified: read at commit f8c0b08dcb the option, the flag and its readers, and that `bgpd_options` is appended to the command line of bgpd. The time argument of `-K` is optional. Nothing was run | 2026-12-30 |
| In FRR 10.7.1 a hard `clear bgp <x>` of a session in OpenSent, OpenConfirm or Established writes Cease/Administrative Reset (6/4) to the socket at once, once per active address family of the neighbor. `clear bgp ipv4 unicast <x>` writes one. A `neighbor <x> shutdown` right after it adds no NOTIFICATION while the neighbor is in Clearing or Idle. The next dial is due about 2 seconds after the clear. If a new session is already in OpenSent or later, the shutdown writes Cease/Administrative Shutdown (6/2) on that new connection. When both sides sent the N bit of RFC 8538, each is a Hard Reset (6/9) with 6/4 or 6/2 inside; FRR sends the N bit by default. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_peer_clear and clear_ip_bgp_all, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_clear and peer_flag_modify_action, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_write_notify and bgp_notify_send_hard_reset, https://github.com/FRRouting/frr frr-10.7.1 lib/event.c event_fetch_inner_loop | verified: read at commit f8c0b08dcb. That the state has left Established before the second command is read is inferred: the stop event is queued, and queued events run before new input. Nothing was run | 2026-12-30 |
| FRR 10.7.1 sends an eBGP neighbor the best path that it learned from that same neighbor. It does not when the neighbor has `solo` or `sender-as-path-loop-detection` (both off by default), when an outbound policy or a received prefix ORF denies the route, when the route carries a community that forbids it (NO_ADVERTISE, NO_EXPORT), or when `bgp ebgp-requires-policy` is on and there is no outbound policy. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c subgroup_announce_check, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp.c peer_lonesoul_or_not | verified: read at commit f8c0b08dcb. The only test of the sender against the receiver needs the `solo` flag, and the AS_PATH test needs its own flag. The community names are from the comment at the call, not from bgp_community_filter. Nothing was run | 2026-12-30 |
| BIRD 3.4.1 accepts `long lived graceful restart on;` and `long lived stale time <0 to 16777215>;` in a BGP protocol, and both also inside a channel. `on` makes the LLGR capability (71) list each channel, with the stale time (3600 by default) and the Forwarding State bit only while it recovers from a start with `-R`. Without the statement the mode is `aware`: the capability is sent and lists no family. `graceful restart off` together with long-lived `on` is a configuration error. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y bgp_proto and the channel options, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_postconfig, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_prepare_capabilities and the capability writer | verified: read at commit 55eefb619e the grammar, the defaults and the octets written. Nothing was run | 2026-12-30 |
| After an error, BIRD 3.4.1 restarts the BGP protocol, waits the error delay and then `connect delay time` (5 seconds by default, at least 1) before it dials. Errors are: a NOTIFICATION sent or received with a code other than 6, and a send hold timeout. The delay starts at the first number of `error wait time` (60) and doubles up to the second (300), so `1, 5` gives 1, 2, 4, 5. During it BIRD also closes incoming connections with no BGP message. An error 300 seconds or more after the last one (`error forget time`) starts at the first number again. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_update_startup_delay and bgp_initiate and bgp_startup and bgp_active and bgp_error and bgp_incoming_connection_single, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_notification, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y | verified: read at commit 55eefb619e. Nothing was run | 2026-12-30 |
| A Cease (code 6), a closed connection or a refused dial adds no error delay in BIRD 3.4.1: it dials again after `connect delay time`. `connect retry time` counts only for a dial that gets no answer. A delay left by an earlier error is not cleared by a session that came up, so it counts again at a later restart of the protocol; a `disable` or `restart` from the CLI clears it. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_notification, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_sock_err and bgp_connect_timeout and bgp_decision and bgp_initiate and the shutdown hook | verified: read at commit 55eefb619e every assignment of the delay. That it survives a session is inferred from the absence of a reset. Nothing was run | 2026-12-30 |
| BIRD 3.4.1 prints the protocol name in the brackets of `show route`, for static routes too, so a protocol named `own` gives `[own <time>]`. Two paths of one network, the best first: `10.90.1.0/24         blackhole [own 12:00:00.123] * (200)`, then 21 spaces and `unicast [ze_peer 12:00:01.456] (100) [AS65001i]`, then a line of a tab and `via 172.30.0.2 on eth0`. Only the first line of a network has the prefix, padded to 20 columns, and `*` marks only the best path. `from <address>` follows the time when the sender is not the next hop. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-show.c rt_show_rte and rt_show_net, https://gitlab.nic.cz/labs/bird v3.4.1 proto/static/static.c static_get_route_info, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/attrs.c bgp_get_route_info, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-attr.c ea_show_nexthop_list, https://gitlab.nic.cz/labs/bird v3.4.1 lib/timer.h | verified: read the format strings at commit 55eefb619e. The sample lines are composed from them, not captured. After 20 hours the time becomes a date. A `!` stands for `*` when the kernel refused the route. Nothing was run | 2026-12-30 |
| `show route all` in BIRD 3.4.1 prints the same first line for each path, prefix on the first one only, and then one indented line per attribute, `<tab><name>: <value>`. The next hop stays `<tab>via ...`. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-show.c rt_show_rte, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-attr.c ea_show and ea_show_list | verified: read at commit 55eefb619e. Community lists have their own printers, not read. Nothing was run | 2026-12-30 |
| In an OPEN sent within 120 seconds of its start, FRR 10.7.1 in restart mode sets the Restart State bit with and without `-K`. It sets the Forwarding State bit with `-K` alone, unless `bgp graceful-restart preserve-fw-state` is configured, which sets it without `-K` too. With `-K` both bits stay past the 120 seconds until the restart is complete, so up to a longer `select-defer-time`. In helper mode the capability lists no family, so there is no Forwarding State bit to read. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_peer_send_gr_capability, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h bgp_gr_is_forwarding_preserved and bgp_in_graceful_restart and bgp_update_gr_completion, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c bgp_create | verified: read at commit f8c0b08dcb the two conditions and every place that sets their flags. Nothing was run | 2026-12-30 |
| BIRD 3.4.1 with `graceful restart on` lists its channels in code 64 with both bits clear after a start without `-R`. After a start with `-R` it sets both bits in every OPEN it sends until the recovery ends. The recovery ends when no channel is awaited any more, or after `graceful restart wait`. A protocol that stops because of an error leaves the recovery, and its next OPEN has both bits clear. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_prepare_capabilities, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c graceful_restart_recovery and graceful_restart_init and graceful_recovery_done and proto_do_stop, https://gitlab.nic.cz/labs/bird v3.4.1 sysdep/unix/main.c | verified: read at commit 55eefb619e where `gr_recovery` is set, read and cleared. That the later OPEN is clear is inferred from proto_do_stop clearing the mark. Nothing was run | 2026-12-30 |
| BIRD 3.4.1 has no command `reload in <proto>` and answers it with `No such command`. It has `reload bgp in <proto>` and `reload filters in <proto>`. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/config.Y (the RELOAD commands), https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y (the RELOAD commands), https://gitlab.nic.cz/labs/bird v3.4.1 client/commands.c cmd_expand | verified: read at commit 55eefb619e. Nothing was run | 2026-12-30 |
| `reload bgp in <proto>` in BIRD 3.4.1 sends a normal ROUTE-REFRESH for each channel when the neighbor announced capability 2. Capability 70, the import table and graceful restart make no difference, and it sends the request before the End-of-RIB of the neighbor too. Without capability 2 it prints `not reloading, route refresh unavailable`, and `not reloading, not up` when the protocol is not up. `reload filters in <proto>` sends the same request only without an import table; with one it filters the stored routes again. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_reload_in and bgp_reload_routes and bgp_conn_enter_established_state, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_create_route_refresh, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c proto_cmd_reload and channel_reload | verified: read at commit 55eefb619e. Nothing was run | 2026-12-30 |
| BIRD 3.4.1 ignores a BoRR that arrives before the End-of-RIB of a neighbor that sent code 64. It logs `BEGIN-OF-RR received before END-OF-RIB, ignoring`, and ignores the EoRR too. FRR 10.7.1 ignores such a BoRR as well; `docs/architecture/update-building.md` has the Facts row on what FRR does with a BoRR and an EoRR. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_refresh_begin and bgp_refresh_end, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-30 |
| `clear bgp ipv4 unicast <x> soft in` in FRR 10.7.1 sends the request to an Established neighbor with capability 2, and tests neither graceful restart nor End-of-RIB. With `soft-reconfiguration inbound` it sends nothing. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_clear_soft, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_send | verified: read at commit f8c0b08dcb. Nothing was run | 2026-12-30 |
| When code 64 lists a family with a Restart Time of 0 and code 71 has a stale time for it, FRR 10.7.1 and BIRD 3.4.1 mark the routes LLGR_STALE at once at the loss of the session, and keep them. FRR keeps them for the smaller of the received stale time and its own `bgp long-lived-graceful-restart stale-time`, whose default of 0 removes them at once. BIRD keeps them for the received stale time, within its minimum and maximum. Routes with NO_LLGR go. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_stop and bgp_graceful_restart_timer_expire and bgp_set_llgr_stale, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_capability_llgr, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_handle_graceful_restart and bgp_graceful_restart_timeout, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/attrs.c bgp_rte_modify_stale | verified: read at commits f8c0b08dcb and 55eefb619e. That a timer of 0 fires in the next event loop is inferred. Nothing was run | 2026-12-30 |
| The kind of loss decides whether a helper keeps routes. FRR 10.7.1 keeps them when the TCP connection closes. After a NOTIFICATION, or when its own hold timer expires, it keeps them only when both sides sent the N bit and it is no Hard Reset. BIRD 3.4.1 keeps them when the TCP connection closes, when its hold timer expires (with long-lived) and when a new connection comes in. A NOTIFICATION from the neighbor, Cease included, makes BIRD drop them. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_fsm_holdtime_expire, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_notify_receive, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_sock_err and bgp_hold_timeout and bgp_incoming_connection_single, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_notification | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-30 |
| When the neighbor is back with the family in code 64 and its Forwarding State bit set, FRR 10.7.1 and BIRD 3.4.1 keep the stale routes until End-of-RIB. The `stalepath-time` of FRR, 360 seconds from the loss, still ends them when the session came back within it. The long-lived stale timer of BIRD goes on after the return, and removes them when it expires. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_peer_process_gr_cap_clear_stale and bgp_graceful_stale_timer_expire, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_long_lived_stale_timeout and bgp_graceful_restart_done | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-30 |
| FRR 10.7.1 ignores a family in code 71 that no earlier code 64 of the same OPEN listed. BIRD 3.4.1 does not depend on the order of the two. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_capability_parse and bgp_capability_llgr, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c (the capability reader) | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-30 |
| To keep long-lived routes, FRR 10.7.1 needs `bgp long-lived-graceful-restart stale-time <1-16777215>`, set before the OPEN of the neighbor arrives. Its default helper mode is enough for the rest. BIRD 3.4.1 needs no statement: its long-lived mode is `aware` by default. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_llgr_stalepath_time, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_postconfig | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-30 |
| When code 64 lists no family (with a Restart Time of 0) and code 71 lists one, FRR 10.7.1 keeps nothing when the session is lost. BIRD 3.4.1 keeps the routes while the neighbor is down, marked LLGR_STALE at once, and drops them when the session is back with the same capabilities. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_stop and bgp_peer_process_gr_cap_clear_stale, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_capability_llgr, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_clear_route_node, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_handle_graceful_restart and bgp_graceful_restart_timeout and bgp_graceful_restart_done, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/attrs.c bgp_rte_modify_stale | verified: read at commits f8c0b08dcb and 55eefb619e. Nothing was run | 2026-12-30 |
| In `show bgp neighbor <x> json` of FRR 10.7.1, a family that is configured and that the received code 64 does not list is under `gracefulRestartInfo` with `fBit` false, as one with a clear Forwarding State bit is. `neighborCapabilities.addressFamiliesByPeer` tells the two apart: it lists only the families of code 64, each with `preserved` when the bit was set, or is the string `none`. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_show_peer_gr_info_afi_safi and bgp_show_peer_gr_capability | verified: read at commit f8c0b08dcb. Nothing was run | 2026-12-30 |
| When code 64 lists no family, `show protocols all` of BIRD 3.4.1 prints only the line `Graceful restart` for it, with no `Restart time:`, `Restart recovery`, `AF supported:` or `AF preserved:`. So a Restart State bit that is set does not show either. For a listed family with a clear Forwarding State bit, `AF preserved:` has nothing behind it. The block `Long-lived graceful restart` has its own two lines, from code 71. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_show_capabilities and bgp_show_afis | verified: read at commit 55eefb619e. Nothing was run | 2026-12-30 |

## The suites, one per protocol area

| Protocol area | Peer implementation | Scenario directory | Native action |
|---------------|---------------------|--------------------|---------------|
| BGP (session, capability, NLRI, community, policy) | Docker: FRR, BIRD, GoBGP, Teraplane, StayRTR | `test/interop/scenarios/` | `./le test integration interop` |
| IPsec (IKEv2, EAP, MOBIKE) | Docker: strongSwan | `test/interop-ipsec/` | `./le test integration interop-ipsec` |
| L2TP | Docker | `test/interop-l2tp/` | `./le test deployment l2tp`, and `./le test deployment l2tp-ppp` for the full PPP and NCP path |
| PPPoE (Ze as client) | Docker: accel-ppp | `test/interop-pppoe/` | `./le test deployment docker-pppoe-accel` |
| PPPoE VPP mechanism (manual Phase 0 proof) | Source-built patched VPP, pppd 2.5.5 and an independent traffic host | Native plain, namespace and VLAN plans in `internal/le/test/deployment/vpppppoe/` | `./le test deployment vpp-pppoe run`, through `./le test qemu docker-lab lab "test deployment vpp-pppoe run"` on Ze's kernel |
| VPP failure lifecycle (exec, FRR interop, Debian 13 KVM systemd & A-19) | Docker (`ze-vpp-deployment` + FRR 10.7.1) and Debian 13 KVM (`vpp-bundle.tar.zst`) | Scenarios in `internal/le/test/deployment/vpplifecycle/` | `./le test deployment vpp-lifecycle run` |
| RADIUS (admin login: PAP, CHAP, EAP, Filter-Id) | Docker: FreeRADIUS | `test/interop-radius/scenarios/` | `./le test integration interop-radius` |
| RADIUS (subscriber: accounting, CoA and Disconnect) | Docker: FreeRADIUS, an xl2tpd + pppd LAC | `test/interop-radius-subscriber/scenarios/` | `./le test integration interop-radius-subscriber` |
| RSVP-TE (Ze as transit) | Docker: freeRouter, ingress and egress | `test/interop-rsvpte/scenarios/` | `./le test integration interop-rsvpte` |
| Multi-node topologies (several Ze nodes, any suite's images, named links) | Docker: any registered image | `test/interop-topology/scenarios/` | `./le test integration interop-topology` |

The PPPoE suite's `pppoe-shared-access-two-clients` scenario uses the actual
daemon and two pppd 2.5.5 clients on one native VLAN. Its checker requires
separate discovery, authenticated IPCP, kernel interfaces and bound traffic,
then independent teardown with the original survivor still forwarding. It is
classless fixture support, with no CoS or native-retirement claim.
<!-- source: internal/le/interoplab/pppoe/shared_access_check.go -- checkSharedAccess -->

<!-- source: internal/le/test/integration/gates.go -- interop, interop-ipsec, interop-radius, interop-radius-subscriber, interop-topology and interop-rsvpte verbs -->
<!-- source: internal/le/test/deployment/actions.go -- l2tp, l2tp-ppp, docker-pppoe-accel verbs -->

The L2TP lab's `lcp-restart-timer-pppd` scenario first proves a working PPP
data path, then loses pppd's LCP replies after a live restart. It measures Ze's
configured 500 ms retransmission, exact three-request budget and subsequent
CDN from the relay's monotonic wire observations. The lab page describes the
peer source and the final kernel cleanup assertion.
<!-- source: internal/le/interoplab/l2tp/lcp_restart.go -- checkLCPRestart -->

Its `l2tp-renegotiation-xl2tpd` and `l2tp-renegotiation-reauth-xl2tpd`
scenarios have the relay inject one LCP Configure-Request on a live,
RADIUS-authenticated session and forward everything else, so Ze and pppd 2.5.5
both renegotiate. The scenarios require LCP and IPCP to reopen on the same
address and traffic to flow again. After the operator's clear, the RADIUS
backend must hold one Accounting-Start and one Stop with the same
`Acct-Session-Id`. It must hold one Access-Request with `reauth-interval` 0,
and two for the same User-Name, with one fresh CHAP round on the wire, when
periodic re-authentication is in force.
<!-- source: internal/le/interoplab/l2tp/lcp_renegotiation.go -- runLCPRenegotiation -->

Every suite discovers its scenarios the same way. `Discover`
(`internal/le/interoplab/discover.go`) reads the scenario directory, keeps the
subdirectories, sorts the names lexically, and joins each one against the
owning checker registry. A scenario with no checker, or a nil checker, is an
ERROR rather than a skipped test, so a fixture and its registry cannot silently
disagree. Nothing depends on the order: each scenario gets its own setup, check
and teardown.

A reader outside a suite asks for its scenarios through the suite's catalog.
Each lab registers one in its `register_catalog.go` (`interoplab.RegisterCatalog`,
`internal/le/interoplab/catalog.go`), built on the same `Discover` call and
checker map its runner uses, so a name cited elsewhere is a name the runner
runs. `./le feature check` resolves a feature's Interop entry
`<suite>/<scenario>` this way, and names the registered suites when it refuses
one it does not know. The catalog also declares `RunScenario`, which runs ONE
scenario through the lab's own `RunAt` with the name as its selector, winning
over the lab's selector variable. `./le feature run` records an interop
green run through it, against the scenario directory's git tree id, so a
feature's Supported claim needs a current green run of each scenario it counts
(`docs/contributing/feature-maturity.md`, "Recorded runs").

The catalog is also where a lab declares where it lives and how the repository
runs it: `Package` (the checker directory), `ScenarioRoot`, `SelectorVariable`
and `Action` (`<command> <area>/<verb>`). The lab's own runner reads the same
`scenarioDirectory` and `selectorVariable` constants, so the declaration and
the run cannot disagree. Static carrier metadata (`SuiteMeta`) lives in
`internal/le/interoplab/suites`, registered without importing lab runners or
`internal/component/plugin/all`; each lab's `register_catalog.go` copies those
fields, and `interoplab.RegisterCatalog` panics if they disagree. `./le rfc`
derives its interop carriers from `SuiteMeta` so `internal/le/rfc` and core dev
tools do not link lab runners or `plugin/all`, and `./le rfc record` runs one
scenario through the declared action and selector.
<!-- source: internal/le/interoplab/catalog.go -- Catalog, SuiteMeta, RegisterSuiteMeta -->
<!-- source: internal/le/interoplab/suites/suites.go -- BGP, IPsec, L2TP, PPPoE, RADIUS, RADIUSSubscriber, RSVPTE, Topology -->
<!-- source: internal/le/rfc/carriers.go -- interopTrees, interopSuiteOf -->

<!-- source: internal/le/interoplab/catalog.go -- RegisterCatalog, CatalogNamed, Catalog.RunScenario -->

A scenario directory carries only declarative inputs its runner reads: `ze.conf`
plus the peer configuration and argument files that topology needs. Assertions
never live there. They are typed Go checkers under `internal/le/interoplab/`:
BGP builds its registry from `scenarioOperations` in
`internal/le/interoplab/bgp/checkers.go`, and IPsec declares `scenarioCheckers`
in `internal/le/interoplab/ipsec/checkers.go`. A checker waits for readiness,
asserts the protocol behaviour, verifies stability where the scenario needs it,
and returns an error on failure.

A scenario directory is NAMED and carries no numeric prefix. The name is the
scenario's identity: `Discover` matches it exactly, `./le test integration` takes it
as a scenario selector, and specs, journal rows and code comments cite it.

The L2TP suite registers each scenario's checker, plan, kernel prerequisite
and image selection together. Discovery, catalog lookup and image selection
read those registrations. The scale scenario derives its cleanup containers
and failure-log peer names from its peer declaration, so adding another LAC
does not require a second cleanup inventory.
<!-- source: internal/le/interoplab/l2tp/scenarios.go -- registerScenario, scenarioCheckerMap, imageBuilds -->
<!-- source: internal/le/interoplab/l2tp/register_scale.go -- init -->
<!-- source: internal/le/interoplab/l2tp/scale_plan.go -- scalePeerTemplates, scaleScenarioPlan -->

### Marked raw policy output at a native receiver

This section describes the scenario's assertions. It reports no completed run.

`bgp-atomic-policy-admission-frr` sends received IPv4 routes through a public
SDK export filter to FRR. The checker releases the real TCP source only after
the sessions and initial EORs are ready. It verifies the marked originals at
FRR before it releases unsafe rewrites and an accepted subset.
<!-- source: internal/le/interoplab/bgp/check_atomic_policy.go -- checkAtomicPolicyFRR -->

The final table
must retain the useful marked sibling and an independent control. It must also
retain an unmarked rewrite and a later permitted route. It must omit the
forbidden replacement and the withdrawn originals. Ze's actual Adj-RIB-In must still hold every
original source key, and the sessions must remain unchanged.
<!-- source: internal/le/interoplab/bgp/check_atomic_policy.go -- checkAtomicPolicyFRR -->

The checker waits for the complete final table. A later permitted prefix alone
does not prove an earlier source removal complete. An active RIB recovery
owner can select its withdrawal or a permitted replacement asynchronously.
The scenario still requires the exact final absences and useful routes.
<!-- source: internal/le/interoplab/bgp/check_atomic_policy.go -- checkAtomicPolicyFRR, requireAtomicPolicyFinal -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor, run, decide -->

The source's MED values select the filter answers independently of peer
behavior. Those answers include a more-specific marked destination, a removed
marker, and a useful exact subset. The test uses iBGP toward FRR so a changed MED
proves the attribute edit without an eBGP MED removal. The kept subset's new MED also distinguishes
it from its old advertisement. The restriction on marked output is described in
[egress attribute rules](https://github.com/ze-software/ze/blob/main/docs/architecture/bgp/egress-attribute-rules.md).
<!-- source: internal/le/interoplab/bgp/helper_atomic_policy.go -- atomicPolicyAnswer -->
<!-- source: test/interop/scenarios/bgp-atomic-policy-admission-frr/ze.conf -- frr peer -->

FRR10.7.1's [`bgp_attr_atomic`](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_attr.c)
accepts the zero-length marker, and
[`route_vty_out_detail`](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_route.c)
exposes it as `atomicAggregate`. Its
`bgp_nlri_parse_ip` and `bgp_withdraw` apply received withdrawals to the
peer's path. The checker reads that native state and requires populated
positive controls before it judges any absence.
<!-- source: internal/le/interoplab/bgp/check_atomic_policy.go -- requireAtomicPolicyRoute, requireAtomicPolicyFinal -->

### Role export policy on a roleless destination

`bgp-role-export-roleless-destination-frr` runs FRR as a Customer whose
Ze-side session deliberately declares no role. A raw Customer source permits
`customer` and its route must reach FRR; BIRD's source permits only
`provider` and its route must remain absent there. Ze's received RIB must
hold both source prefixes, and FRR must also hold Ze's independent control
route. The positive source detects failure to observe the destination's OPEN;
the negative source detects failure to insert egress on a roleless destination.
Before reading FRR's negative result, the checker waits for Ze's completed
`export-set` rejection naming FRR's address and advertised Customer role.
The source peers have receive-only forwarding bindings, making FRR the sole
send-granted target. The received RIB alone is not a forwarding fence.
BIRD's `bgp_fire_tx` drains queued UPDATEs before its initial End-of-RIB, so
the source worker's FIFO cannot produce that decision from an earlier EOR.

FRR 10.7.1's `bgp_open_capability` emits a configured `local_role`, and
`bgp_role_violation` rejects an absent remote Role only with strict mode.
Its `bgp_otc_filter` accepts an unmarked route as Customer and sets OTC
locally. BIRD 3.4.1's `bgp_update_attrs` adds OTC only for a configured
Provider, Peer or RS, so this unconfigured sender originates no OTC.
These peer-source contracts are in
[FRR's OPEN code](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_open.c),
[FRR's route code](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_route.c)
and BIRD's [attribute code](https://gitlab.nic.cz/labs/bird/-/blob/v3.4.1/proto/bgp/attrs.c)
and [packet sender](https://gitlab.nic.cz/labs/bird/-/blob/v3.4.1/proto/bgp/packets.c).
<!-- source: internal/le/interoplab/bgp/register_role_export.go -- init -->

### Ordinary selected BGP transit

`bgp-best-route-transit-frr` and `bgp-best-route-transit-bird` put Ze between
two native sources and a native recipient. Ze explicitly loads and attaches
`bgp-rib` and its receive store, with no route-server or reflector process.
Interface-only static host routes resolve the sources' actual next hops;
no redistribution rule exports those system routes.

The shorter source path must reach the recipient first. Its withdrawal must
replace that output with the already retained backup's longer path. Removing
the backup must withdraw the prefix. An independent native control remains
useful through all three phases, and a third prefix remains selected in Ze
while the recipient's export policy excludes it. The checker reads native
tables and exact AS_PATHs, with FRR additionally reporting the next hop. It
requires both original inputs before the first withdrawal and unchanged first
BGP sessions with completed initial EORs at the end.

The extra native peers are registered only for these scenario identities;
their images, daemon arguments and readiness checks come from the lab's
prepared native peer. No new role is inferred by the common dispatcher.
These are scenario assertions; a source file or unit oracle alone is not a
passing interop result.
<!-- source: internal/le/interoplab/bgp/register_best_route_transit.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_best_route_transit.go -- checkBestRouteTransit -->
<!-- source: internal/le/interoplab/bgp/prepare_best_route_transit.go -- bestRouteTransitCopyPeer -->

### Route server pre-policy Adj-RIB-In retention and replay exclusion

`bgp-route-server-filtered-adj-rib-in-frr` extends `bgp-route-server-frr` with
FRR 10.7.1 originating both an accepted prefix (`10.99.0.0/24`) and an
import-policy-denied prefix (`10.99.1.0/24`) to a `rs-client true` Ze route
server, with BIRD 3.4.1 as the second `rs-client true` peer. Ze's
`show rib bgp | adj-rib-in` must retain both prefixes under FRR's peer address with
`10.99.1.0/24` marked `filtered: true` and `filter-step: peer-policy-chain`,
`show rib bgp | adj-rib-in | status` must report `total-routes: 2` and
`filtered-routes: 1`, and `show rib bgp` must omit `10.99.1.0/24`. BIRD must
receive `10.99.0.0/24` with transparent AS_PATH `65002` and never receive
`10.99.1.0/24`, both on the live rail and after bouncing `ze_peer`
(`birdc disable ze_peer` then `birdc enable ze_peer`) so `bgp-rs` replays from
`bgp-adj-rib-in`.
<!-- source: internal/le/interoplab/bgp/check_rfc7947_filtered.go -- checkRouteServerFilteredAdjRIBIn -->

## Tested Daemons

| Daemon | Version | Image | Query Method | What It Validates |
|--------|---------|-------|--------------|-------------------|
| FRR | 10.7.1 | `quay.io/frrouting/frr:10.7.1`, pinned by digest (`interoplab.FRRImage`, one declaration for the BGP, IPsec and L2TP labs and the perf runner) | vtysh | eBGP, iBGP, route exchange, GR, communities, MD5, route server |
| BIRD | 3.4.1 | Built from the upstream `v3.4.1` tag on Debian trixie (`test/interop/Dockerfile.bird`, which refuses a tag moved off the pinned commit). BIRD 3 line only (`ai/META-DECISIONS.md`); Alpine 3.24 packages 3.2.4, and 3.4.0 built on Alpine 3.24.3 dies with SIGILL in `rte_announce_to` on the first route it imports | birdc | eBGP, route exchange, triangle topologies |
| GoBGP | 4.11.0 with the export-reload source patch | Checksum-verified release and build-time source diff (`golang:1.27-alpine3.24`, `test/interop/Dockerfile.gobgp`) | gobgp CLI, and `gobgp-paths` (a gRPC ListPath reader) for the families the CLI cannot name; it prints each attribute through GoBGP's `String()`, and an Extended Communities attribute also through its `MarshalJSON`, because `String()` writes an IPv4-address-specific Route Target and Route Origin alike | eBGP, route injection and verification |
| Teraplane | Commit `32d8ef6f` (21 December 2026) | Built from the pinned upstream commit (`golang:1.27-alpine3.24`, runtime `alpine:3.24.3`, `test/interop/Dockerfile.teraplane`) | `teractl show bgp neighbor <ip> [received]` | eBGP over IPv4 and over IPv6 with a userspace router: its BGP speaker is a fork of GoBGP v3 on its own TCP/IP stack, so the lab takes the address off the container's `eth0` before it starts. Routes and withdrawals in both directions |
| StayRTR | 0.6.4, patched to write its queued Error Report before it closes | Go builder (`golang:1.27-alpine3.24`, runtime `alpine:3.24.3`, `test/interop/Dockerfile.stayrtr`) | HTTP `/rpki.json` export | RTR (RFC 8210) as the CACHE, so Ze is the client of an implementation that is not its own. Origin validation answers (RFC 6811) against VRPs a third party encoded |
| pmacct `pmbmpd` | 1.8.0 | `pmacct/pmbmpd:v1.8.0` | JSON msglog file | BMP (RFC 7854, RFC 9069) as the COLLECTOR. pmacct decodes the per-peer header, the Peer Up Information TLVs and the Peer Down reason itself, so a scenario reads another implementation's reading of Ze's bytes rather than a string Ze emitted |
| Unbound | 1.26.2 | Built from the upstream release on `alpine:3.24.3` (`test/interop/Dockerfile.unbound`; Alpine 3.24 packages 1.25.2) | `kdig` from the `dnsclient` container; the query log on stderr (`log-queries`) | Upstream recursive resolver of Ze's LAN DNS resolver (`dns-resolver-forward-unbound`): Ze's answer per query equals Unbound's own, a repeated query reaches Unbound once, and a truncated UDP reply is retried over TCP |
| Knot DNS | 3.6.2 | Built from the upstream release on `alpine:3.24.3` (`test/interop/Dockerfile.knot`; Alpine 3.24 packages 3.5.10). The same image runs the `dnsclient` LAN host, with Knot's `kdig` and Alpine's dhcpcd 10.5.2, the latest upstream release | `kdig` | Authoritative server of the lab zone `lab.example.` behind Unbound, and behind Ze directly in `dns-resolver-dhcp-lan` and in the L2TP lab's `dns-resolver-l2tp-subscriber` (`172.29.0.7`), where the xl2tpd + pppd LAC learns Ze's resolver through IPCP (`usepeerdns`) and resolves with busybox `nslookup` (`docs/labs/l2tp-interop.md`) |
| dhcpcd | 10.5.2 | Alpine package in `test/interop/Dockerfile.knot` | `dhcpcd --dumplease` | DHCPv4 client of Ze's DHCP server: the lease and its option 6 (`dns-resolver-dhcp-lan`, and the topology suite's `access-up`, where option 6 must hold the CPE's IPCP servers); the lease, its server identifier (`dhcp_server_identifier`) and the DHCPNAK it logs on a reboot (`dhcpv4-server-shared-segment-dhcpcd`) |
| nginx | 1.30.9 | `nginx:1.30.9-alpine` (`test/interop/Dockerfile.nginx`) with per-run ephemeral IP-SAN TLS certificates | JSONL access log (`/run/nginx/access.jsonl`) recording status, request validators, and sent validators | URL-sourced `policy address-group` conditional GETs over trusted HTTPS (`address-group-url-nginx`): verifies both `ETag` and `Last-Modified` on the initial `200`, `304 Not Modified` on unchanged refresh, and `200` with kernel nftables set updates after changing size and mtime |
| ExaBGP | API 6.0.0 contract fixtures | Compiled Go wire server | Wire byte comparison | Byte-for-byte encoding across all address families |
<!-- source: internal/le/interoplab/bgp/prepare.go -- peer helpers and scenario preparation -->
<!-- source: internal/le/interoplab/bgp/run.go -- scenario orchestrator -->
<!-- source: test/interop/Dockerfile.gobgp -- pinned release, source patch and runtime artifact -->
<!-- source: test/interop/Dockerfile.nginx -- pinned nginx HTTPS peer image -->
<!-- source: test/interop/scenarios/address-group-url-nginx/ -- nginx HTTPS conditional GET (304) and 200 refresh interop scenario -->
<!-- source: internal/le/interoplab/bgp/prepare_address_group_url_nginx.go -- prepareNginxPeer, writeNginxLabTLS -->
<!-- source: internal/le/interoplab/bgp/check_address_group_url_nginx.go -- checkAddressGroupURLNginx -->

The conditional-MED collector check requires a single AS number in the received
AS_PATH. It uses the shared AS-number parser, so decimal and dotted spellings
identify the same source without accepting a multi-AS path.
<!-- source: internal/le/interoplab/bgp/check_med_pmacct_epoch.go -- medWholeSetInputCriteria -->

### GoBGP export-reload successor proof

`bgp-export-reload-gobgp` and `bgp-export-reload-secondary-gobgp` are new
successor scenarios, not recovery of the historical four-peer experiment.
Their registered leaf checker uses GoBGP's actual SIGHUP configuration reload.
Both exact scenario identities also register their native peer preparation
with the shared preparation registry; the common dispatcher contains no
scenario-specific feature calls or rendered-directory-name heuristics.
The ordinary scenario uses the global RIB; the secondary scenario uses
route-server clients, with secondary selection enabled only toward FRR and
disabled toward the independent FRR sink. Ze and BIRD originate fixed routes.
Neither source changes its routes after the baseline fence.
Ordinary export-policy AS_PATH matching includes GoBGP's already-prepended
AS65005 (`65005 65001` for the primary source); route-server matching sees the
unprepended source path. Their fallback expectations must not be interchanged.

The phase configurations exercise reject-to-accept, accept-to-reject,
attribute-only unchanged-best changes, export-rejected best with an acceptable
backup, import-driven replacement, last-candidate removal, simultaneous import
removal and export rejection, repeated reload, and restoration. Exact FRR and
sink route objects are the delivery oracle. GoBGP's computed Adj-RIB-Out is
retained only as diagnostic policy state, never as delivery evidence.

Repeat retains a byte-identical configuration and the native
no-policy-difference reload path. Two separately armed, one-shot native
`CLOSE_NOWRITE` watches observe the actual running configuration file, one per
SIGHUP. Only the daemon reads that file while either watch is armed. The second
read proves that GoBGP's serial signal loop returned from the first
`UpdateConfig` and consumed the unchanged file again before restore overwrites
it. The first reload has completed; the second read does not claim its own
`UpdateConfig` completion or acknowledge a wire queue. Both receiver tables,
source counters and original-session checks remain required.
Native CLI capability collections are normalized once at their parser boundary
as canonical JSON multisets, retaining duplicate multiplicity and exact values.
GoBGP emits remote capabilities by iterating a map, so array order is not session
identity. The original OPEN bytes remain independently retained in the packet
capture; normalization does not replace that wire evidence.

The GoBGP container starts a bounded native packet capture before starting
the patched v4.11.0 daemon against a writable container-local config copy.
Only these two topologies start GoBGP first and await its native CLI readiness
before starting the active source peers. This retains the original handshakes
without collecting avoidable connection-refused attempts during daemon startup.
The observation runtime is Alpine 3.24.3 with GNU coreutils 9.11-r0, tcpdump
and inotify-tools 4.23.9.0-r0. The shared native-capture lifecycle owns and reaps
the packet capture; each one-shot file observer also requires joined completion.
<!-- source: internal/le/interoplab/bgp/prepare_gobgp_reload.go -- prepareGoBGPReloadPeers -->
<!-- source: test/interop/Dockerfile.gobgp -- native capture runtime -->

The daemon and CLI build from the checksum-verified v4.11.0 release with
[`gobgp-v4.11.0-export-reload.patch`](https://github.com/ze-software/ze/blob/main/test/interop/gobgp-v4.11.0-export-reload.patch)
applied before compilation. Policy reload performs retained-input processing
followed by export reconciliation. A second change withdraws a secondary
destination that was actually sent when import removes its last candidate and
the new export policy rejects every old candidate. Both changes use GoBGP's
existing outgoing queue and sent-route bookkeeping.
<!-- source: test/interop/Dockerfile.gobgp -- patched release build -->
<!-- source: test/interop/gobgp-v4.11.0-export-reload.patch -- UpdateConfig and sendSecondaryRoutes -->

The image retains the exact patch input that its builder applied. Before reading
configuration files, the checker reads those bytes and their SHA256 from the
running GoBGP peer. They must match this checkout's declared patch and the named
runtime artifact. Missing, empty, different or inconsistent evidence refuses the
proof; an upstream version string cannot replace the applied source identity.
The observed bytes and digest remain in `proof.json` as `gobgp-patch` and
`gobgp-patch-sha256`, beside the actual image and binary identities.
<!-- source: internal/le/interoplab/bgp/check_gobgp_reload_patch.go -- gobgpReloadProof.identifyPatch -->
<!-- source: internal/le/interoplab/bgp/check_gobgp_reload.go -- gobgpReloadProof.identify -->

The checker retains original OPENs, the complete captured interval, exact
source Adj-RIB-In attributes, receiver tables, daemon identities and counter
fences. Unknown route documents, failed queries, missing capture completion,
capture loss, a reconnect, or source UPDATE/ROUTE-REFRESH after the baseline
cannot establish a reload proof. Never-sent routes must remain absent without
spurious withdrawals. All phases remain proof debt until the native run
actually reaches them; a first-phase failure proves no later phase.

The scope is stable-session, non-ADD-PATH IPv4 unicast only. Original
four-peer configurations, OPENs and captures remain missing; ADD-PATH IDs and
send-max, VRFs, deferred families and preexisting orphan advertisements remain
unverified. These successors neither replace that evidence nor discharge the
fifteen historical live-checker obligations.
<!-- source: internal/le/interoplab/bgp/register_gobgp_reload.go -- successor registration and phase contract -->
<!-- source: internal/le/interoplab/bgp/check_gobgp_reload.go -- native reload and retained observations -->


`bgp-local-pref-strip-gobgp` reuses the bounded single-session relay below in
transparent mode: it changes neither OPEN nor UPDATE nor KEEPALIVE bytes.
The existing GoBGP destination remains AS 65003 with external peer AS 65001;
only its transport neighbor moves to the relay at `.10`. A RIB cannot prove
LOCAL_PREF stripping: [GoBGP v4.11.0 `ProcessMessage`](https://github.com/osrg/gobgp/blob/v4.11.0/internal/pkg/table/table_manager.go#L38-L98)
removes the attribute before storage for an external, non-route-server-client
peer, including this fixture's peer.

The wire proof covers a declared interval on that original connection, not its
future traffic. Ze's direction must contain the original OPEN and KEEPALIVE,
all three injected subjects (the third follows EOR and arrives in a later
UPDATE than the first two), and the `10.54.255.0/24` FIFO fence after them.
RFC 4271 Section 4.3: "An UPDATE message is used to advertise feasible routes
that share common path attributes to a peer, or to withdraw multiple
unfeasible routes from service (see 3.1)." Routes in one UPDATE share one
attribute set and arrive together, so the fence is accepted in the UPDATE that
completes the three subjects, in either NLRI order inside it. The whole UPDATE
is validated before its subjects and fence count. A fence in an UPDATE that
leaves a subject outstanding, a second fence, and a subject in an UPDATE after
the fence's are refused, and the attribute checks apply to every NLRI an
UPDATE carries. The injector sends the fence two of Ze's KEEPALIVEs after the
third subject: bgp-rib keeps the routes it still owes a destination in a map, so
two routes owed together can leave in either order. Only after forwarding and recording that full fence
can the reverse worker begin reading its subsequent KEEPALIVE barrier. Each
closed capture ends with its actual source/target endpoints, exact frame count
and declared boundary. Timeout, EOF, truncation or the 256-frame limit cannot
produce a completion marker. The checker revalidates both intervals, exact
speaker identities, AS 65004 / ze's own next hop and every LOCAL_PREF code 5,
while retaining all three arrivals and both surviving native sessions. The
workers keep forwarding later bytes, which are explicitly outside the proof.
When the relay session ends on a transport error, the relay records it as
`transport-error` in its `-result.json` file and also prints
`extended relay transport error: <cause>` to stdout, so the speaker's docker
logs carry it. A failed checker's dump reads both ("Debugging Failures").
<!-- source: internal/le/interoplab/bgp/check_local_pref_wire.go -- declared-interval sequence and strict oracle -->
<!-- source: internal/le/interoplab/bgp/extended_relay.go -- runExtendedRelay, extendedRelayDump -->
<!-- source: internal/le/interoplab/bgp/extended_relay.go -- transparent forwarding and attributed completion -->

The Extended Message FRR scenarios use a bounded, single-session relay that
changes capability 6 in OPEN only. It records Ze's original OPEN separately,
leaves UPDATE and KEEPALIVE bytes unchanged, caps each direction at 256 frames,
and joins both socket workers before returning. FRR 10.3.1 gated extension
bilaterally (not re-observed at 10.7.1, the release the lab runs), so its facing
OPEN always advertises capability 6 while Ze's facing advertisement varies
independently. This isolates Ze's directional behavior
without replacing FRR's UPDATE producer or consumer.
<!-- source: internal/le/interoplab/bgp/extended_relay.go -- runExtendedRelaySession, captureExtendedRelay -->

The producer is `frr` at host `.3`; the consumer is a separate `frr-sink` at
host `.15`, both in AS 65002, with distinct native router IDs matching those
addresses. Relays `.10` and `.11` connect them to Ze independently. The consumer
originates no test routes: its decoded path must come from `.11` with AS_PATH
`65001 65002`, and `allowas-in 1` admits the producer's AS once.
The old one-daemon topology presented the same `(AS, router ID)` on two configured
Ze peers. Ze's default identifier-claim policy then rejected the second OPEN with 2/3
through `Peer.validateOpen`, `routerIDClaims.claim`, and
`Session.runOpenValidator`. This was not RFC 4271 Section 6.8 TCP collision
resolution, which closes the losing connection with Cease.
[RFC 6286 Section 2.1](https://www.rfc-editor.org/rfc/rfc6286#section-2.1)
says an identifier "should be unique within an AS"; Section 2.2 mandates Bad BGP
Identifier for zero or a self-identifier from an internal peer, not this case.
Section 3 explicitly mentions parallel sessions between the same speakers.
Ze's default now accepts that second session and warns
(`allow-shared-router-id`, `docs/guide/configuration.md`). The fixture keeps
distinct native speakers, which raise no warning, and does not rewrite
identifiers in transit.
FRR's [`bgp_open_make`](https://github.com/FRRouting/frr/blob/frr-10.3.1/bgpd/bgp_packet.c)
writes each peer's native `local_id` into its OPEN.
<!-- source: internal/le/interoplab/bgp/register_extended_message.go -- independent producer and consumer -->
<!-- source: internal/le/interoplab/bgp/check_extended_message.go -- consumer route queries and per-daemon session generations -->

No test route is originated from the producer's startup configuration. The checker
first requires both native FRR sessions to be `Established` and both Ze peers
to report `peer-state: established` through `show bgp peer | json`. These
two-sided observations share one 60-second readiness deadline. Only then does
it originate the baseline once through FRR's existing `vtysh` path and require
its decoded path at the consumer. Large and later control routes follow
through the same origin path. This is a first-origination barrier, not a route
retry or session replacement.
The source relay starts before the sink relay. A startup `network` announcement
could therefore reach `reactorForwardRSSection` before the sink has live
`forwardFacts`, when that destination is correctly skipped. These live fast-path
fixtures do not attach the route-server/Adj-RIB-In event consumers for retained
peer-up replay, so waiting for the sink afterward cannot recover that earlier
announcement. FRR's Established state alone is insufficient: FRR can receive Ze's
initial KEEPALIVE before Ze processes FRR's KEEPALIVE. Ze's peer list reports
the session FSM under `state` and `Peer.State()` under `peer-state`.
`Peer.runOnce` publishes negotiated encoding contexts and forwarding facts
before publishing `PeerStateEstablished`, so `zePeerState` reads `peer-state`
as the local admission barrier. The checker reuses `waitZePeerState` for each
original relay peer and retains the independent FRR observations. It changes
neither AS-loop policy nor capability permissions.
<!-- source: internal/le/interoplab/bgp/check_extended_message.go -- first baseline origination after two-sided peer readiness -->
<!-- source: internal/le/interoplab/bgp/check_special.go -- waitZePeerState, zePeerState -->

The FRR-facing Extended Message relays start only after the native configuration probes pass.
Ze's CLI must list both relay peers. Each destination FRR daemon's last passive
neighbor must reach `Active (passive)`, after `peer_unshut_after_cfg` clears the configuration hold.
A listening TCP socket or successful `show version` is not sufficient: FRR
`bgp_accept` can close a connection while configuration is still loading.
These barriers use the existing ordered `ReadyProbe` hooks, with probe-specific
environment and required stdout strings. Probes with no required strings retain
exit-only readiness; relays to other daemons and other speaker personalities retain their startup order.
No readiness probe opens a BGP connection, and the relay never reconnects a
connected socket.

Ze's own probe waits for a listener whenever Ze answers a peer it never dials.
The runner starts the peers in order, Ze before the third-party BGP daemons,
and waits on each probe before it starts the next. When the config a Ze starts from (`ze.conf`, or
`ze-peer.conf` for a second Ze) gives a peer `connection remote connect false`,
or holds a dynamic group, the probe runs `ss -ltn` and requires `:<port> ` for
each such peer's listen port: 179 unless `connection local port` sets another.
The question is answered from the parsed config, so a comment that names
`connect false` decides nothing. Without the barrier, BIRD or FRR can dial
before Ze listens, and the refused dial waits the daemon's connect-retry (120
seconds by default), which outlasts the session budget. A Ze that dials every
peer keeps the probe that only runs `true`, because it redials the daemons
started after it on its own backoff. A relay barrier keeps the listener check:
one `sh` runs `ss -ltn` and then the peer list, and the probe requires both
sets of strings.
<!-- source: internal/le/interoplab/bgp/ze_ready.go -- zeReadyProbe -->
<!-- source: internal/le/interoplab/bgp/ze_ready_bgp.go -- zePassiveListenPorts -->
<!-- source: internal/le/interoplab/bgp/extended_relay.go -- prepareExtendedRelayPeers -->

The listener resolver is compiled under `ze_bgp`, like the BGP engine it
reads. A build without that feature refuses a BGP listener query rather than
reporting readiness without resolving the peer and group inheritance. A config
without a BGP block still owes no BGP listener.
<!-- source: internal/le/interoplab/bgp/ze_ready_nobgp.go -- zePassiveListenPorts -->

A GoBGP-facing relay, as in `bgp-local-pref-strip-gobgp`, is gated the same way.
GoBGP's `InitialConfig` calls `StartBgp`, which opens the listener, before it
adds its neighbors, and `passConnToPeer` closes a connection from an address it
has no peer for ("Can't find configuration for a new passive connection").
GoBGP's barrier is `gobgp neighbor <relay address>`, which must print
`BGP neighbor is <relay address>`: it fails with "not found neighbor" until
`AddPeer` has run. `gobgp global -j` is no barrier, because it answers as soon
as `StartBgp` has run. Ze's CLI must also list the relay peer, and the relay
starts after GoBGP.
<!-- source: internal/le/interoplab/bgp/extended_relay.go -- prepareExtendedRelayPeers, nativeRelayReady, dialExtendedRelay -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- scenarioPeers -->
<!-- source: internal/le/interoplab/lab.go -- waitPeer -->

That barrier admits the relay; it does not make GoBGP's session come up in
time for the injector. Under load GoBGP's session to the relay has reached
Established well over a minute after Ze started, while the injector used to
announce after four of Ze's KEEPALIVEs (about 20 s), so its burst reached
GoBGP, if at all, through the route server's peer-up replay rather than the
forward rail the wire capture judges. The injector therefore waits on a state:
its `inject.msg` declares `option=await-file` with its own 240 s bound, and
the checker writes that file into the injector's container only after FRR and
GoBGP report their sessions Established and Ze's `show bgp peer` holds
both destination peers (`.3` and the relay `.10`) `established`, the state the
forward rail reads. While it waits the injector answers Ze's KEEPALIVEs, so
the 15 s hold does not expire. After the burst and End-of-RIB it waits for two
more of Ze's KEEPALIVEs before the third subject, a full interval wherever the
release fell in Ze's cycle, so the third reaches GoBGP in a later UPDATE than
the first two.
<!-- source: internal/le/interoplab/bgp/check_rfc.go -- releaseLocalPrefInjector, localPrefRelease -->
<!-- source: internal/test/peer/await_file.go -- awaitFile, awaitFileBound -->

Bounded readiness waits check cancellation before each probe, including the
first. A simultaneously ready poll tick cannot admit another probe after
cancellation is observed. Failure retains the last measured state or probe
error and does not start dependent peers or the scenario checker.
<!-- source: internal/le/interoplab/wait.go -- Wait -->

A failed check names what the peer printed, not only what the checker
expected. A wait that measured the peer but timed out ends its error with
`last output:` and the last value its probe returned: text as the peer printed
it, any other value in Go's `%v` form. A wait whose value is a verdict, such as
a bool or a count, also ends with `last answer:` and the text its probe last
read. A one-shot assertion over an answer it read ends with `searched output:`
and that answer. Every quoted answer is trimmed and cut to its last 40 lines and
its last 4096 bytes, with a note on its first line saying how much was cut, so
a full routing table cannot flood the report. An empty answer is named as
empty.
<!-- source: internal/le/interoplab/output.go -- OutputExcerpt, WithSearchedOutput, WithLastAnswer -->
<!-- source: internal/le/interoplab/wait.go -- waitNotReadyError, waitValueExcerpt -->

`Lab.Query` refuses a command that exited 0 and printed nothing with an
`EmptyAnswerError`, kept apart from an exec that failed or was cut short. The
BGP suite's positive waits (`waitContains`, `waitContainsFold`,
`waitContainsAny`) read that refusal as a measured empty answer, so a route
that never arrives times out with `last output: (the peer printed nothing)`.
FRR's vtysh prints nothing for an empty `show ipv6 route ospf6`, and before
this the red read "never measured peer state", which names a peer that never
answered. An empty answer still satisfies no positive wait. A negative wait
keeps the refusal, because there an empty answer would read as absence.
<!-- source: internal/le/interoplab/lab.go -- EmptyAnswerError, Query -->
<!-- source: internal/le/interoplab/bgp/check_engine.go -- queryAnswered, answered -->

The shared FRR BGP route wait reads an exact-prefix `show bgp <family>
<prefix> json` answer for presence: the top-level prefix must match and its
`paths` must be a nonempty array of objects. Absence instead reads `show bgp
<family> json` and requires FRR's default-VRF table envelope with a `routes`
object. Only that table's missing exact-prefix key, or an empty array under
that key, proves absence. A prefix query's `{}` cannot: FRR 10.7.1 also emits
it when no BGP process exists. Errors, missing fields, unrelated JSON, and a
different prefix's per-prefix answer are not measured absence.
<!-- source: internal/le/interoplab/bgp/check_engine.go -- waitFRRRoute, jsonHasRoute -->

Installed-route assertions use FRR's native zebra JSON for BGP and OSPF,
including IPv6 link-local installation. One entry under the exact prefix key
must carry the matching prefix and expected protocol, with `selected`,
`destSelected`, and `installed` true. Its matching next-hop object must itself
carry both `active` and `fib` true. A protocol, state, address substring, or
next hop found in another entry cannot satisfy the proof. These fields come
from FRR 10.7.1
[`vty_show_ip_route`](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/zebra/zebra_vty.c#L550-L665)
and
[`nexthop_json_helper`](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/lib/nexthop.c#L1231-L1331).
The pure boundary regressions supplement, not replace, live scenario proof;
source identity alone does not establish the identity of a running image.
<!-- source: internal/le/interoplab/bgp/check_rfc_predicate.go -- requireRouteInstalledVia -->

`bgp-ospf-redistribute-default-frr` follows FRR's real OSPF dummy subnet
10.82.0.0/24 through Ze's redistribution consumer and back to FRR over eBGP.
It requires the producer address 10.82.0.3/24, OSPF point-to-point network
type on ze-redist0, Full adjacency, Ze's exact protocol-250 kernel route
via FRR, and established BGP before judging the received path. FRR's native
BGP JSON must report the exact prefix, one valid best path from external
peer Ze, AS_PATH `65001`, and exactly Ze's session-local address as next hop.
The connected subnet remains owned by FRR, so this assertion reads its
BGP RIB. It does not require zebra to replace that connected route. Ze's
final originated-route send guard withholds a next hop owned by the
destination peer. Reverting the consumer to explicit IGP-gateway origination
therefore meets that guard here; the useful path must use Ze's endpoint.
The counterfactual requires the real OSPF and BGP prerequisites alongside
the missing accepted path. Receiver absence alone does not establish where
the route stopped. FRR 10.7.1's `bgp_update` independently refuses a host-route
NLRI matching one of its local addresses, so an accepted path for its own
/32 is an invalid expectation. Its point-to-point OSPF producer advertises
the configured /24 subnet, which preserves the same next-hop discrimination.
The existing registered peer-preparation hook creates and raises ze-redist0
before FRR starts; zebra configures its address. FRR explicitly refuses
network-type changes on lo, so the producer is an ordinary dummy interface.
<!-- source: internal/le/interoplab/bgp/check_ospf_redistribute_default.go -- checkOSPFRedistributeDefault -->
<!-- source: internal/le/interoplab/bgp/check_ospf_redistribute_default_predicate.go -- requireRedistributedExternalPath -->
<!-- source: internal/component/bgp/reactor/session_write.go -- Session.writeUpdateGated -->
<!-- source: internal/le/interoplab/bgp/prepare_ospf_redistribute_default.go -- prepareOSPFRedistributeDefaultPeers -->

This scenario enables debug only for the consumer's `bgp.redistribute` and
the upstream `redistribute.orchestrator` logger at startup, so its actual
injection command survives. After failure, read-only diagnostics capture
FRR's BGP table, neighbor counters and routes, and Ze's log rings, peer state,
advertised RIB, OSPF routes, system-RIB candidates and metrics. The reads share
an independent 15-second deadline and retain query errors alongside the
original assertion failure. The recorder keeps full query answers; the error
report carries bounded excerpts.
<!-- source: test/interop/scenarios/bgp-ospf-redistribute-default-frr/ze.conf -- system log -->
<!-- source: internal/le/interoplab/bgp/check_ospf_redistribute_default_diagnostics.go -- ospfRedistributeDefaultDiagnostics -->

The FRR readiness producers are
[`peer_unshut_after_cfg`](https://github.com/FRRouting/frr/blob/frr-10.3.1/bgpd/bgpd.c),
[`bgp_start`](https://github.com/FRRouting/frr/blob/frr-10.3.1/bgpd/bgp_fsm.c), and
[`bgp_accept`](https://github.com/FRRouting/frr/blob/frr-10.3.1/bgpd/bgp_network.c).

All five `bgp-extended-message-*-frr` fixtures build the native FRR attribute
through four `EXTENDED` route-map sequences of 100 distinct large communities.
The first sets the attribute; the next three use `additive`, with `on-match next`
on the first three sequences. FRR therefore accumulates all 400 values (4800
attribute-value octets) on one route without exceeding its 4096-byte VTY input
buffer. Repeating `set large-community` within one sequence is not equivalent:
FRR replaces the previous set rule of that kind.
The FRR producers are [`config_from_file`](https://github.com/FRRouting/frr/blob/frr-10.3.1/lib/command.c),
[`route_map_add_set` and `route_map_apply_ext`](https://github.com/FRRouting/frr/blob/frr-10.3.1/lib/routemap.c),
and [`route_set_lcommunity`](https://github.com/FRRouting/frr/blob/frr-10.3.1/bgpd/bgp_routemap.c).

Before teardown, a failed Extended Message checker reads both relays' result
JSON, original/delivered frame captures, TCP socket tables, and last 80 log lines.
The diagnostic queries share a 15-second deadline and preserve read errors and
the original assertion failure. They do not retry or replace the BGP session.
<!-- source: internal/le/interoplab/bgp/check_extended_message.go -- checkExtendedMessages, extendedFailureDiagnostics -->

`bgp-parsed-empty-mp-unreach-frr` drives the parsed forwarding path from an
ASN4 source to a two-octet recipient, with real FRR behind the OPEN-only relay.
Both sessions negotiate IPv4 and IPv6 without ADD-PATH. The FRR fixture supplies
a local IPv6 address: IPv6-family negotiation still needs it on IPv4 transport.
After initial synchronization, the source seeds a route, withdraws it in an
UPDATE carrying an empty IPv6 MP_UNREACH, then sends a genuine standalone IPv6
EOR in a separate epoch. Distinct-MED announcements fence each epoch.
<!-- source: internal/le/interoplab/bgp/speaker_parsed_empty_mp.go -- runParsedEmptyMPSource, parsedEmptyMPPhase -->

For the `parsed-empty-mp-source` speaker, explicit `--result <path>` selects the
JSONL capture path and places its readiness marker at `<path>.ready`. Both files
are created exclusively with mode 0600. Each run needs fresh paths: an existing
file or symlink causes an error rather than an overwrite.
<!-- source: internal/le/interoplab/bgp/speaker_parsed_empty_mp.go -- runParsedEmptyMPSource, writeParsedEmptyMPReady -->

Without `--result`, the defaults remain `/tmp/parsed-empty-mp-source.jsonl` for
the capture and `/tmp/parsed-empty-mp-ready` for readiness. The scenario checker
still reads these fixed defaults inside the isolated lab.
<!-- source: internal/le/interoplab/bgp/speaker_parsed_empty_mp.go -- parsedEmptyMPSourceCapture, parsedEmptyMPSourceReady -->
<!-- source: internal/le/interoplab/bgp/check_parsed_empty_mp.go -- checkParsedEmptyMPFRR, parsedEmptyMPWaitHistory -->

This capture-path meaning belongs to the parsed-empty-MP source. The generic
`runOracleSpeaker` uses `--result` for its textual verdict instead.
<!-- source: internal/le/interoplab/bgp/speaker.go -- runOracleSpeaker -->

The checker requires FRR installation and removal, complete source and recipient
wire histories, the negotiated AS_PATH widths, and unchanged FRR daemon/session
identity. A mixed withdrawal must not manufacture an EOR; the later genuine
marker must survive. Before teardown, pass and failure both retain `proof.json`
under the native session scratch directory of the checkout the suite runs from,
including fixture inputs, captures, FRR table, PID, version and logs. The checker
resolves that directory against `CheckContext.Checkout`, never the working
directory, and refuses when no checkout is given. Required capture or write
failures fail the proof. Diagnostic collection has a cancellation-independent
fifteen-second bound.
<!-- source: internal/le/interoplab/bgp/check_parsed_empty_mp.go -- checkParsedEmptyMPFRR, parsedEmptyMPDiagnostics -->
<!-- source: internal/le/interoplab/bgp/proof_directory.go -- retainedProofDirectory -->
<!-- source: internal/le/interoplab/bgp/check_parsed_empty_mp_wire.go -- parsedEmptyMPCapture, parsedEmptyMPHistory -->

### FSM error subcodes read by FRR

Four registered RFC 6608 scenarios use a bounded single-session relay with an
actual FRR peer: `bgp-fsm-error-opensent-frr`,
`bgp-fsm-error-openconfirm-frr`, `bgp-fsm-error-established-frr`, and the
`bgp-fsm-valid-handshake-frr` control. They are test inputs; their presence is
not a claim that a native run has passed.

The relay holds FRR's original OPEN in the OpenSent case and delivers FRR's
actual KEEPALIVE. In OpenConfirm it holds FRR's KEEPALIVE and replays FRR's
captured OPEN after observing Ze's KEEPALIVE. In Established it replays that
OPEN only after Ze forwards the configured `10.66.8.0/24` route. No error
packet is manufactured by the fixture. The control forwards the original
handshake and requires FRR to report Established and hold that route.

The fatal oracles require the complete Ze NOTIFICATION, exact Error Code 5,
subcode 1/2/3 and one Data octet naming the triggering message, followed by
natural EOF from both original connections. FRR's parsed notification log must
independently name the received code/subcode and exactly one Data byte with the
expected value. The OpenConfirm and Established scenarios also require FRR's
neighbor JSON to record the received reset. In the OpenSent scenario FRR itself
remains OpenConfirm: Ze sends no KEEPALIVE, so `bgp_establish` has not transferred
the accepted connection to FRR's configured peer. That configured peer's reset
fields describe another object; the parsed receive log is the native evidence
for this original connection.
The checker retains the capture, native observations, image identity and
version together under the session scratch. Missing source OPENs, replacement
connections, invented replay bytes, incomplete state witnesses, absent Data,
transport truncation and missing peer evidence are refusals.

FRR 10.7.1's `bgp_notify_receive` saves the received fields, `bgp_notify_print`
prints the parsed Data count and hex when `bgp log-neighbor-changes` is set,
and `bgp_show_peer_reset` publishes the received reset in neighbor JSON.
The local reference checkout at `cd39d029` is FRR 10.5.3; the deciding paths
were also read at the lab's pinned 10.7.1 tag before writing these assertions.
<!-- source: internal/le/interoplab/bgp/register_fsm_error.go -- fsmRelayCases -->
<!-- source: internal/le/interoplab/bgp/speaker_fsm_error.go -- runFSMErrorRelay, fsmRelay.handshake -->
<!-- source: internal/le/interoplab/bgp/check_fsm_error_wire.go -- judgeFSMRelay, judgeFRRFSMNotification -->
<!-- source: internal/le/interoplab/bgp/check_fsm_error.go -- checkFSMErrorFRR -->

### AS-zero raw writes observed before FRR

`bgp-as-zero-raw-frr` sends real operator `send bgp ... raw hex ... type update`
commands through an established session, with FRR 10.7.1 behind the existing
transparent relay. Ze's configured two-octet mode omits capability 65; FRR still
advertises it, so the raw diagnostics use OLD AS_PATH/AGGREGATOR widths and
retained four-octet compatibility fields. Four twins exercise AS_PATH,
AS4_PATH, AGGREGATOR and AS4_AGGREGATOR. The AS4_PATH twin pairs AS_TRANS with
non-mappable 70000; the AS4_AGGREGATOR twin pairs an AS_TRANS aggregator with
70000. FRR must decode each prefix, reconstruct the expected AS_PATH and report
the ordinary or reconstructed aggregator ASN with identifier `192.0.2.9`. Four raw
replacements then contain zero in the respective ASN field. Every replacement
must reach the relay as the subject's withdrawal, followed by a later valid
control route on the same FIFO stream. Exact complete-frame comparison through
that fence rejects a leaked zero even if FRR refuses it. Native table and session
queries require all subjects gone, the control present and the original session
still Established. This scenario covers explicit raw IPv4 origination; it does
not claim ADD-PATH ownership, ordinary origination or either forwarding rail.

FRR's `bgp_attr_aspath_check` withdraws eBGP AS_PATH zero;
`bgp_attr_aggregator` and `bgp_attr_as4_aggregator` discard zero aggregators;
`bgp_attr_munge_as4_attrs` reconstructs compatibility attributes from an OLD
speaker and ignores them when the sender advertised ASN4. Captured OPENs must
match the deliberate OLD-to-NEW boundary, preventing a different width from
passing this fixture. Its raw-diagnostic mode does not claim conformance for
the separate NEW-speaker capability-advertisement obligation.
Thus remote absence or native AS4-attribute storage alone would prove too little.
These contracts were read in [FRR 10.7.1's attribute
parser](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_attr.c).
The checker retains commands, original wire snapshots, native RIB/session
answers and FRR image/version under the current session scratch. The native
scenario passed. Removing the final outbound AS-zero guard made its checker
reject the fifth UPDATE because an announcement escaped instead of a withdrawal.
<!-- source: internal/le/interoplab/bgp/check_as_zero_wire.go -- checkASZeroRawFRR -->
<!-- source: internal/le/interoplab/bgp/check_as_zero_wire_oracle.go -- judgeASZeroWire -->

### Raw VPNv6 family admission observed before FRR

`bgp-raw-vpnv6-family-admission-frr` exercises operator `send bgp ... raw hex ...`
commands in both body (`type update`) and full-packet forms against two FRR 10.7.1
peers behind transparent wire relays (`speaker` at `.10` to `frr` at `.3`, and
`speaker2` at `.11` to `frr-sink` at `.15`). `frr` negotiates both `ipv4/unicast`
(AFI 1 / SAFI 1) and `ipv6/mpls-vpn` (AFI 2 / SAFI 128); `frr-sink` negotiates
`ipv4/unicast` only. After both sessions reach Established and emit their initial
End-of-RIB markers, Ze sends valid labeled VPNv6 raw UPDATEs (`2001:db8:4659::/48`
in body form and `2001:db8:465a::/48` in full-packet form, RD `65001:100`, labels
1000 and 1001, third-party global next hop `2001:db8:ffff::1`) and an IPv4 fence
(`10.46.1.0/24`) to `frr`, which must decode both VPNv6 routes and the IPv4 fence
verbatim. On `frr-sink`, Ze sends the same pure VPNv6 body and full-packet
commands, a mixed raw UPDATE carrying both unnegotiated VPNv6 (`2001:db8:465b::/48`)
and negotiated IPv4 (`10.46.2.0/24`), and a standalone IPv4 control/fence
(`10.46.255.0/24`). The transparent capture on `speaker2` must show zero wire
frames for the pure VPNv6 commands, the mixed UPDATE emitted with its VPNv6
`MP_REACH_NLRI` stripped and only `10.46.2.0/24` retained, and `10.46.255.0/24`
delivered cleanly with both sessions uninterrupted.

In FRR 10.7.1, [`bgp_update_receive`](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_packet.c)
skips `NLRI_MP_UPDATE` when `!peer->afc[afi][safi]` before calling `bgp_nlri_parse`,
so checking `frr-sink`'s empty VPNv6 table alone cannot detect a leaked VPNv6 frame.
On the negotiated session, `bgp_mp_reach_parse` (`bgpd/bgp_attr.c`) decodes the
24-octet `BGP_ATTR_NHLEN_VPNV6_GLOBAL` next hop, `bgp_nlri_parse_vpn`
(`bgpd/bgp_mplsvpn.c`) decodes the labeled VPNv6 NLRI, and `bgp_show_table_rd` /
`route_vty_out_detail` (`bgpd/bgp_route.c`) expose the RD table, remote label,
AS_PATH and next hop in JSON. The native scenario passed against FRR 10.7.1.
Restoring the `!w.raw` bypass in `adjOutWrite.section` and rebuilding the Ze
image made `judgeRawVPNv6Wire` reject the first UPDATE on `speaker2` because the
unnegotiated VPNv6 `MP_REACH_NLRI` escaped onto the IPv4-only wire.
<!-- source: internal/le/interoplab/bgp/register_raw_vpnv6_admission.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_raw_vpnv6_admission.go -- checkRawVPNv6FamilyAdmissionFRR -->
<!-- source: internal/le/interoplab/bgp/check_raw_vpnv6_admission_oracle.go -- judgeRawVPNv6Wire, requireRawVPNv6FRRRoute -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- adjOutWrite.section -->
<!-- source: test/interop/scenarios/bgp-raw-vpnv6-family-admission-frr/ze.conf -- frr-vpnv6, frr-v4only -->

## Prerequisites

| Requirement | Used By | Notes |
|-------------|---------|-------|
| Docker | Interop tests | Containers for FRR, BIRD, GoBGP, Ze |
| A Docker daemon kernel with every feature Ze enrolls | Interop tests, `docker-*` deployment proofs, the `l2tp`, `vpp` and `vpp-iface` proofs, `TestVPPSRv6ServiceRoute`, the terminal-demo render and validate mode unless every selected demo is `portable`, the `./le perf` ze DUT, `./le verify evidence release-candidate` | Checked before any image build or container start; see "The Docker host kernel check" |
| ~1.5 GB disk | Interop tests | Docker images (Go builder, FRR, Alpine) |
| Docker | `./le test integration clean`, `./le test integration docker-peers` | No Ze kernel: neither runs Ze in a container |

The interop test network uses `172.30.0.0/24`. MD5 authentication scenarios require
`NET_ADMIN` capability (granted automatically by the orchestrator).

## Real VPP SRv6 service-route proof

Run the focused service-route proof through native admission:

```bash
./le job run label vpp-srv6 command go test -tags integration -count=1 \
  -timeout 30m ./internal/le/test/deployment \
  -run '^TestVPPSRv6ServiceRoute$' -v
```

This test reuses the deployment VPP image, its container (`NET_ADMIN`,
`/dev/net/tun` and `/dev/vhost-net`, never `--privileged`), build recipes,
sockets, and staged Ze configuration. Its container may lock 256 MiB of memory,
because the AF_PACKET rings of its one interface lock 76 MiB and Docker's own
limit can be 8 MiB. It does not replace the legacy
`./le test deployment vpp` population. Docker, Go, a VPP image with the
SRv6 API and AF_PACKET plugin, and a Docker kernel with veth support are required.
The managed phase also needs `/usr/bin/vpp` and writable `/etc/vpp`. It sets
`vpp memory hugepage-size default`, so its 64M heap, 1024 buffers and 16M stats
segment are on ordinary pages and the host needs no hugepage reservation.
`ZE_VPP_DOCKER_IMAGE`, `ZE_VPP_DOCKER_PLATFORM`, and `ZE_VPP_DOCKER_GOARCH` select
the image and matching target architecture through the existing VPP settings.
The test prints the selected image, VPP version, and retained scratch directory.
<!-- source: internal/le/test/deployment/vpp_srv6_integration_test.go -- TestVPPSRv6ServiceRoute -->
`TestVPPBondLACPDeployment` proves an LACP bond over two members in the same
image, with `NET_ADMIN`, `SYS_ADMIN` and `IPC_LOCK` and never `--privileged`:

```bash
./le job run label vpp-bond command go test -tags 'integration ze_core ze_vpp' \
  -count=1 ./internal/plugins/iface/vpp -run '^TestVPPBondLACPDeployment$' -v
```

<!-- source: internal/plugins/iface/vpp/bond_deployment_integration_linux_test.go -- TestVPPBondLACPDeployment -->

`TestVPPLinkFollowsTheCableDeployment` proves against real VPP v26.06 (`ze-vpp-deployment:latest`)
that an `active-backup` bond and its VLAN sub-interface keep `admin up` and drop operational state to
`down` (with `interface/down` events for both bond and VLAN) when all bond members go down, and
regain `up` (with `interface/up` for both) when a member returns:

```bash
./le job run label vpp-link-carrier command go test -tags 'integration ze_core ze_vpp' \
  -count=1 ./internal/plugins/iface/vpp -run '^TestVPPLinkFollowsTheCableDeployment$' -v
```

<!-- source: internal/plugins/iface/vpp/link_carrier_deployment_integration_linux_test.go -- TestVPPLinkFollowsTheCableDeployment -->

Two tests prove that the VPP firewall follows `mac match`. Ze starts its own VPP in a
container of the same image, and VPP calls two other ports `uplink` and `printer`:

```bash
./le job run label vpp-fw-mac command go test -tags integration -count=1 \
  -timeout 30m ./internal/le/test/deployment \
  -run '^TestVPPFirewall(FollowsMACMatch|CardArrives)Deployment$' -v
```

`TestVPPFirewallFollowsMACMatchDeployment` sends packets through a masquerade, a port forward
and a filter on a network instance. It also asks VPP for every port that has NAT or an ACL.
`TestVPPFirewallCardArrivesDeployment` adds the ports of `uplink` and `printer` while Ze runs,
and sends no commit. It gives the new port its address by hand, because the interface
component does not configure a late port that a `mac match` selects. Both need the cached VPP
bundle of the architecture, and the refusal on a cold cache names the command that builds it.

<!-- source: internal/le/test/deployment/vppfirewall_mac_match_integration_linux_test.go -- TestVPPFirewallFollowsMACMatchDeployment, TestVPPFirewallCardArrivesDeployment -->

Two more move a VRRP group between Linux and VPP with one reload of the real `ze`:

```bash
./le job run label vpp-vrrp-move command go test -tags integration -count=1 \
  -timeout 30m ./internal/le/test/deployment \
  -run '^TestVRRP(MovesToVPPInOneCommit|FollowsTheCardBackToLinux)$' -v
```

Each waits until a host on the network hears the group from its virtual MAC address, and until
the side that it left has nothing of it. VPP drives the card through AF_PACKET, so Linux sees
the card the whole time. That VPP takes a PCI card whole and gives it back is not proven.

<!-- source: internal/le/test/deployment/vppvrrp_enters_vpp_integration_linux_test.go -- TestVRRPMovesToVPPInOneCommit -->
<!-- source: internal/le/test/deployment/vppvrrp_leaves_vpp_integration_linux_test.go -- TestVRRPFollowsTheCardBackToLinux -->

These Docker-host integration tests are excluded from the QEMU guest package
population: the guest has no Docker daemon. The native admission command above
runs their real container and packet probes rather than substituting guest mocks.
<!-- source: internal/le/test/qemu/alltests.go -- excludedIntegrationPackages -->
<!-- source: internal/le/test/deployment/vppiface.go -- newVPPIface, containerSpec -->

The compiled peer sends IPv4/unicast MP_REACH with an IPv6 next hop and an
RFC 9252 L3 Service TLV through a real BGP session. Both the container-VPP and
Ze-started phases configure `routing { segment { srv6 { locator local { prefix 2001:db8:96::/64; } } } }`
(disjoint from the `2001:db8:94::/64` link network and `2001:db8:95::/64`
remote SID network). Only Ze installs service policies and steering. The probe
reads VPP's live `sr_policies_dump` and `sr_steering_pol_dump` and CLI output.
It requires an encapsulation policy whose single segment is the received SID,
matching prefix steering in table zero, and on every installed policy and
steering entry a local BSID inside the configured locator prefix
(`locatorPrefix.Contains(bsid)`), never equal to the locator network address
(`bsid != locatorPrefix.Addr()`), and distinct from the received SID
(`bsid != sid`). Two prefixes share a policy. A normal Ze restart against the
still-running VPP must retain the confirmed BSID identity without
duplicates and resume packet forwarding. Withdrawal of one, replacement of one
SID, last-user withdrawal, and reinstallation each have state and packet
assertions.
<!-- source: internal/le/test/deployment/vpp_srv6_probe_integration_linux_test.go -- TestVPPSRv6ServiceRouteProbe, vppSRv6StateMatches, vppSRv6RoutesMatch -->

The same harness then switches to the multi-table Ze-started VPP phase. A test-only external plugin
uses the existing `sdk.Plugin.EmitEvent` ingress to publish best-change entries
for the same prefix in the main table (254) and in tenant tables 1001 and 1002.
This is a separate producer contract from the BGP/sysrib path above, not a claim
of BGP VRF configuration. Ze runs with `fib vpp table-id 7` and the same
`2001:db8:96::/64` `routing segment srv6 locator`, so VPP must steer the
prefix in its tables 7, 1001 and 1002, every policy must look its outer packet
up in table 7, and every policy and steering BSID in VPP's live dumps must
satisfy `locatorPrefix.Contains(bsid)`, `bsid != locatorPrefix.Addr()`, and
`bsid != sid`. Only table 7 has a route to the SIDs, and the probe checks that
table 0 has none. Table 0 is VPP's own default, so a lookup there would lose the
packet, and each packet that leaves proves the lookup in table 7. A route of table
1003, which VPP does not hold, must steer nothing, and Ze must log its refusal.
The proof does not read the doctor finding of that refusal. The probe kills the real managed VPP child, requires a different PID
and a production replay request, restores only interface/underlay prerequisites,
then answers that request through the ordinary event ingress. Restored forwarding,
repeated replay without duplicate BSIDs, replacement in one table, independent
withdrawal, shared-policy retention, and final removal are checked.
The runtime publisher also decodes the exact bytes it sends and requires their
replay marker to match the requested replay, rather than treating an ordinary
incremental event as a replay proof.
Before querying VPP, the probe waits for the binary API handshake's `Connected`
event using the production connector's bounded connection mechanism.
`AllPluginsReady` starts the plugin population; it does not prove the managed
VPP child has opened its API socket. The harness retains the complete managed
daemon/child stdout and stderr in `srv6-managed-daemon.log` and copies the
generated configuration and VPP logfile before container cleanup, including
failures before API readiness.
<!-- source: internal/le/test/deployment/vpp_srv6_managed_probe_integration_linux_test.go -- TestVPPSRv6ManagedProbe, vppSRv6Publish -->
<!-- source: internal/le/test/deployment/vpp_srv6_managed_integration_test.go -- vppSRv6Managed, vppSRv6ManagedConfig -->

The packet oracle injects a unique Ethernet/IPv4 datagram through a veth and
captures VPP's emitted frame. It checks the IPv6 source and received-SID
destination, reduced encapsulation without an SRH, and preserved inner payload
with one TTL decrement. Withdrawal must stop forwarding the corresponding
datagram; adjacent positive probes prevent a dead capture from passing.
The managed phase uses VPP's built-in packet generator for real graph ingress
and Ethernet egress capture, with the same independent byte oracle. It requires
the generated-packet counter to reach one before a negative assertion. Input and
output pcaps and the external plugin's complete test transcript remain in the
scratch directory.
Prerequisite mutations must return their successful CLI response: `vppctl` exit
status zero alone is not acceptance. A failed prerequisite or positive packet
assertion records bounded VPP logging, interface, error, IPv6 FIB, and trace
diagnostics. Packet observations log at most eight frame prefixes per injection;
these diagnostics do not replace the forwarding assertion or extend its deadline.
<!-- source: internal/le/test/deployment/vpp_srv6_probe_integration_linux_test.go -- vppSRv6CLIOutput, vppSRv6Diagnostics -->

BGP uses a service route only when its next hop and its SID both resolve. In the
first phase Ze has a route to each. The next hop is on the network of VPP's
interface, `2001:db8:94::/64`: Ze reads the interface address from VPP, and
`connected` publishes the network. The SIDs are in `2001:db8:95::/64`, which the
configuration reaches through a `static` route. Ze programs that route into VPP,
and the encapsulated packets follow it.

A test-only SDK plugin waits for all plugins to be ready and queries
`show rib | best` until both routes are selected. The BGP probe waits for that
result, and then for VPP to hold the static route under source `ze-fib-vpp`,
before it sends service announcements. After Ze restarts, the plugin publishes
a new process-generation readiness record; the old record cannot satisfy the
barrier. Its actual RIB result remains in `srv6-connected.log`.
VPP keeps the entries of the Ze that stopped, so after the restart the check of
VPP's route can pass on the old entry. Only the first check proves that Ze
programmed the route.
<!-- source: internal/le/test/deployment/vpp_srv6_integration_test.go -- vppSRv6Config -->
<!-- source: internal/le/test/deployment/vpp_srv6_connected_integration_linux_test.go -- TestVPPSRv6ConnectedProbe, vppSRv6AwaitConnected -->
<!-- source: internal/le/test/deployment/vpp_srv6_probe_integration_linux_test.go -- vppSRv6AwaitUnderlay -->

The fixture supplies the interface address, the neighbor and the encapsulation
source. In the managed phase it also makes VPP tables 7, 1001 and 1002, and puts
the route to the SIDs in table 7 alone, because no BGP or static route exists
there. It does so again after VPP restarts. These
prerequisites are not evidence that Ze added underlay provisioning, SID
reachability validation, remote decapsulation, or pre-existing VPP reconnect support.
<!-- source: internal/le/test/deployment/vpp_srv6_wire_integration_linux_test.go -- vppSRv6Packet, vppSRv6PacketMatches -->
<!-- source: internal/le/test/deployment/vpp_srv6_probe_integration_linux_test.go -- vppSRv6Underlay -->
<!-- source: internal/le/test/deployment/vpp_srv6_pg_integration_linux_test.go -- vppSRv6PGUnderlay, vppSRv6PGPacket, vppSRv6PGGenerated -->

Synthetic oracle tests check rejection of wrong policy bindings, BSIDs outside
the configured locator or at host offset 0, reused Service SIDs, tables, SIDs,
and packet fields. They are not dataplane evidence. A real proof requires an
executed, non-skipped `TestVPPSRv6ServiceRoute` result. For discrimination, omit
policy creation in `(*govppSRv6Backend).acquirePolicy`, rerun the command above
to rebuild the daemon, and require failure at the first installed-state assertion. Restore the source
and require the packet proof to pass before claiming closure.
<!-- source: internal/le/test/deployment/vpp_srv6_oracle_integration_linux_test.go -- TestVPPSRv6StateOracle, TestVPPSRv6PacketOracle -->
<!-- source: internal/le/test/deployment/vpp_srv6_integration_test.go -- TestVPPSRv6ServiceRoute -->

## Real VPP label pop, ECMP, stale-sweep and route-table proofs (`mpls-label-pop`, `fib-ecmp`, `fib-stale-sweep`, `fib-vrf-table`)

`./le test deployment vpp` runs its scenarios in order against one VPP
container, or a chosen subset in declaration order when repeatable
`scenario <name>` arguments are passed. VPP userspace proofs (`vpp`,
`vpp-iface`, `vpp-srv6-service-route`) declare `KernelCapabilitiesNone` and
skip the host kernel-capabilities probe.

`ipv4-fib` and `mpls-fib` take a route from an iBGP peer, plain or with a label,
and check that it reaches VPP's FIB and leaves it when the session ends. The next
hop is `10.0.0.1`, and BGP uses a route only when its next hop resolves. So the
harness gives the VPP that Ze starts a command file. It creates a loopback with
`10.0.0.254/24`, which gives Ze a connected route to that network.
<!-- source: internal/le/test/deployment/vppevidencerun.go -- runFIB -->

`mpls-label-pop` is the fourth scenario, after `mpls-fib`, and proves that an LDP egress pop reaches VPP's
MPLS table 0 when the engine, not a `fib { }` block, chooses the label writer
and that `ze show mpls forwarding` reads that live table back from VPP.

Before Ze starts, the harness creates the packet-generator interface `pg0`, so
the VPP interface backend's first interface dump names it. Ze then runs with
`interface { backend vpp; ethernet pg0 { unit default { mpls { enabled true; } } } }`
and `ldp { lsr-id 10.0.0.1; transport-address 10.0.0.1; interfaces lo; }`, and
no `fib { }` block. The container's Linux loopback offers LDP no advertisable
prefix, so the LSR-ID host route is the only FEC LDP originates. Five verdicts
come from VPP's own CLI and two from `ze cli -c "show mpls forwarding | json"`:

| Check | Query | What passes |
|-------|-------|-------------|
| `installed` | `show mpls fib table 0` | Exactly one label of 16 or above holds an `eos` entry whose path is an `ip4` deag and a `neos` entry whose path is an `mpls` deag |
| `mpls-input` | `show mpls interface` | `pg0` is followed by `MPLS enabled` |
| `mpls-forwarding-show` | `ze cli -c "show mpls forwarding \| json"` | The live JSON array lists the LDP label with `operation` `"pop"` |
| `popped` | `show trace` | A frame carrying that label, S set, reaches `mpls-lookup` and then `lookup-ip4-dst` or `ip4-lookup` |
| `unprogrammed-drop` | `show trace` | A frame carrying label 999999 reaches `mpls-lookup`, then `mpls-drop`, and no IPv4 lookup |
| `removed` | `show mpls fib table 0` | After the configuration loses `ldp { }` and the running daemon gets SIGHUP, the label has neither entry |
| `mpls-forwarding-removed` | `ze cli -c "show mpls forwarding \| json"` | After the reload removes `ldp { }`, the LDP label no longer appears in `show mpls forwarding` |

Three FIB scenarios follow `mpls-label-pop`:

- **`fib-ecmp`** (`ecmp-installed`, `member-withdrawn`, `withdrawn`): installs
  a two-path static ECMP route (`10.28.0.0/24` via `10.28.98.1` and
  `10.28.99.1`) under FIB source `ze-fib-vpp`, reloads to remove one member
  while keeping the surviving next hop, and reloads again to withdraw the
  prefix.
- **`fib-stale-sweep`** (`installed`, `survived-stop`, `control-installed`,
  `stale-swept`, `control-preserved`): installs `10.29.0.0/24` under
  `ze-fib-vpp`, kills Ze with `SIGKILL` so graceful shutdown cannot remove the
  route, confirms the orphan survives in VPP, starts a second Ze with only a
  control route (`10.29.1.0/24`), waits past the 30-second sweep window for
  `10.29.0.0/24` to disappear, and confirms the live control route remains.
- **`fib-vrf-table`** (`main-table-installed`, `instance-table-installed`,
  `next-hop-table`, `not-in-table-0`, `instance-table-withdrawn`,
  `withdrawn`): runs Ze with `fib { vpp { table-id 7; } }` and installs
  `10.31.0.0/24` in the main route table and in route table 1001, through
  different next hops. VPP must hold the first in table 7 and the second in
  table 1001, and must hold neither in table 0. A route of table 1001 whose next
  hop is in the main table must have that next hop looked up in VPP table 7.
  The withdrawal from table 1001 must leave table 7 unchanged.

The harness creates VPP tables 7 and 1001 for `fib-vrf-table`, with one
addressed loopback in each, so each next hop resolves in one table only. The
route source is a plugin, `le test fixture vpp/real-vpp-route-tables`, run by the
Linux `le` inside the container: a static route of a named table reaches VPP
through the static plugin's own backend, never through fib-vpp. An absence check
passes only when VPP printed the header of the table that was asked for, so an
empty answer proves nothing. A fib-vpp writer that ignores the route's table
fails `instance-table-installed`, and one that ignores `table-id` fails
`main-table-installed`. The scenario installs no SRv6 steering.

The parsers follow VPP's formatters in FDio/vpp v26.06, the release of the
`ligato/vpp-base:26.06-release` image. `mpls_fib_show` prints each entry with
`format_fib_entry`, whose first token is `format_fib_prefix`: for an MPLS
prefix, `"%U:%U"` of the label and of `format_mpls_eos_bit`, then `"/%d"`.
`format_mpls_eos_bit` writes `MPLS_EOS_BITS`, `"eos"` or `"neos"`, and a
reserved label prints by name, so only an allocated label matches.
`format_fib_path` writes `"%U weight=%d "` with `format_dpo_proto` (`ip4`,
`mpls`) and then `fib_path_type_names`, where a lookup path is `deag`.
`show_mpls_interface_one` prints the interface name, then `"  MPLS enabled"`.
A table 0 miss forwards through `mpls_fib_drop_dpo_index`, whose node is
`mpls-drop`. A frame on an interface without MPLS input meets the
`mpls-not-enabled` feature and never reaches `mpls-lookup`, so `popped` also
proves that Ze enforced `mpls { enabled true; }` in VPP.

The frames go in through the packet generator from a pcap file in the scratch
mount, the pattern of `vppSRv6PGPacket`. `show packet-generator` must count one
generated frame before the trace is judged, so a stream that never ran cannot
pass the drop check.

The scenario is red when fib-vpp no longer consumes label entries, for example
with the `(mpls-fib, entry)` subscription in fib-vpp's `register.go` removed,
or when LDP names `fib-kernel` in `Dependencies` again: `installed` then fails.
The daemon binary is rebuilt by the run itself, so reverting the source and
rerunning `./le test deployment vpp` is enough to show it.
<!-- source: internal/le/test/deployment/vppevidencempls.go -- runMPLSLabelPop, singlePoppedLabel, traceMPLSFrame, vppMPLSInputEnabled, queryMPLSForwarding -->
<!-- source: internal/le/test/deployment/vppevidencefib.go -- runFIBECMP, runFIBStaleSweep, vppFIBSourceNextHops -->
<!-- source: internal/le/test/deployment/vppevidencefibtable.go -- runFIBVRFTable, vppFIBTableConfigWithPorts, vppFIBTableIndex, vppFIBTableHolds, vppFIBTableLacks, vppFIBTableConfig -->
<!-- source: internal/test/fixture/vpp_fixture_route_table_real.go -- realVPPTableProducer -->
<!-- source: internal/le/test/deployment/vppevidence.go -- VPP, selectedScenarioRuns -->
<!-- source: internal/le/test/deployment/vppevidencescenarios.go -- vppMPLSLabelPopConfig, vppStaticFIBConfig -->

## Real VPP NAT44-ED proof (`firewall-nat44`)

`firewall-nat44` is the thirteenth scenario of `./le test deployment vpp`
(run alone with `./le test deployment vpp scenario firewall-nat44`). It places
two VPP TAP interfaces in separate Linux network namespaces (`nat-in` and
`nat-out`) and pairs the outside interface with an LCP host device. Linux
sockets on inside, outside, and router hosts then send and receive real TCP,
UDP, and ICMP traffic through VPP v26.06 (`TestVPPNAT44SocketProbe`). Every
traffic check runs first without the NAT term as a control so passing proves
address translation rather than reachability alone.

Fourteen checks cover translation, interface events, failure rollback, and
restart lifecycle:

- **Translation and router reachability:** `masquerade-reply` (TCP, UDP, and
  ICMP echo translated to the outside interface address), `router-reachable`
  (outside ping, TCP, and UDP to the router and router-initiated TCP with
  default TTL and TTL 2, plus control showing TTL 1 reaches the router only
  without NAT), `dnat-reply` (outside TCP to public address and port forwarded
  to the inside server), `recommit-keeps-session` (open translated session
  survives an unrelated ACL commit), `snat-reply` (inside and router-initiated
  TCP translated to the `snat` pool), and `range-shrunk` (shrinking an `snat`
  pool updates VPP's address list cleanly).
- **Interface events and offline address move:** `late-interface` (outside GRE
  tunnel created after the firewall commit triggers reapply),
  `interface-remade` (changing GRE tunnel endpoints with no firewall edit
  reapplies NAT to the recreated tunnel), and `address-follow`
  (changing the outside interface IPv4 address both by live commit and offline
  while Ze is stopped with `flush-on-shutdown false`, exercising the `-6`
  interface-binding delete re-dump path).
- **Lifecycle, rollback, and removal:** `failed-apply` (a foreign VPP pool
  address refuses the commit before any write and keeps the active connection
  and prior pool), `snat-masquerade-swap` (swapping between `snat` holding the
  interface address and `masquerade` preserves an open `dnat` session),
  `ze-restart` (orderly SIGTERM with default `flush-on-shutdown` removes Ze
  NAT, while `flush-on-shutdown false` and SIGKILL keep connections alive
  across restart with single listings), `vpp-restart` (restarting VPP restores
  NAT with no commit), and `removed` (deleting the last NAT chain leaves zero
  Ze NAT objects and passes traffic untranslated).
<!-- source: internal/le/test/deployment/vppevidencenat44.go -- runFirewallNAT44, vppNAT44Config -->
<!-- source: internal/le/test/deployment/vppevidencenat44_events.go -- runNAT44EventChecks, checkNAT44LateInterface, checkNAT44InterfaceRemade, checkNAT44AddressFollow -->
<!-- source: internal/le/test/deployment/vppevidencenat44_lifecycle.go -- runNAT44LifecycleChecks, checkNAT44FailedApply, checkNAT44Swap, checkNAT44ZeRestart, checkNAT44VPPRestart -->
<!-- source: internal/le/test/deployment/vppevidencenat44_probe_integration_linux_test.go -- TestVPPNAT44SocketProbe -->
<!-- source: internal/le/test/deployment/vppevidencescenarios.go -- VPPScenarioFirewallNAT44 -->

## Real VPP IPsec, cleartext, and AC-10 inbound proof (`ipsec`)

The `ipsec` scenario of `./le test deployment vpp` runs two live GoVPP probes
against the running VPP container, both passing only the logical WAN interface
name via `ZE_VPP_IPSEC_INTERFACE` (never a hand-set `sw_if_index`) and
programming every policy with `IfIndex: 0` (IKE-shaped). Each probe starts a
`vpp.VPPManager`, loads the real `"vpp"` `iface` backend
(`internal/plugins/iface/vpp`), constructs the shipped `vppBackend` via
`newVPPBackend`, resolves the named interface through live
`iface.ResolveVPPIndex` in `SetPolicyInterface`, and verifies the binding via
VPP's `IpsecSpdInterfaceDump` as well as `vppctl show ipsec all`.

### The numbers of SPDs and SAs (`realVPPIPsecNumbers`)

`ze` recognizes its own IPsec rules in VPP by their numbers. Five rows of
[the IPsec Facts](https://github.com/ze-software/ze/blob/main/docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md#facts) (2027-01-01) say how VPP treats
such a number. A real VPP gave these answers on 2027-01-01. The scenario first asks VPP through its binary
API, before the two probes above start. It needs nothing of `ze`, uses numbers outside the
range of `ze`, and leaves no SPD and no SA.

| Check | What VPP is expected to answer |
|-------|--------------------------------|
| `ipsec-spd-number` | It takes the SPD numbers 2000000001, 0 and 4294967295. It refuses one in use with -116, and the delete of an unknown one with -6. The number of a deleted SPD is free at once |
| `ipsec-sa-number` | The same for SAs, also for a number that an SPD has |
| `ipsec-sa-named-by-entry` | An SA that an SPD entry names stays after its delete. Its number is free when the entry is gone |
| `ipsec-spd-delete-keeps-sa` | The delete of an SPD keeps the SA that an entry of it named. A second delete of the SA takes the reference of that entry |
| `ipsec-dead-binding` | VPP takes one SPD for each interface (-12). An interface that is deleted and made again gets the same number and is listed as bound, while `feature_is_enabled` says that its four IPsec features are off. VPP refuses a bind until the old binding is taken away, and then the features are on. An unbind without an interface is refused with -2 |
| `ipsec-numbers-removed` | It holds no SPD and no SA after these checks |

Each check can fail alone, and names the question, the answer and what the Facts say. When
one fails, the scenario stops.
<!-- source: internal/le/test/deployment/vppevidenceipsecnumbers.go -- realVPPIPsecNumbers, vppIPsecNumberGroups, judgeVPPNumbers -->
<!-- source: internal/le/test/deployment/vppevidenceipsecnumbers_probe_integration_linux_test.go -- TestVPPIPsecNumbersProbe -->

### Named WAN SPD bind, operator entries, rebind, and make-before-break rekey

`runIPsec` (`internal/le/test/deployment/vppevidencerun.go`) assigns
`192.0.2.1/24` to the container loopback (`loop0`), creates a temporary second
loopback (`loop1`, `100.64.44.1/24`), and runs `TestVPPRealDataplaneInstalls`
(`internal/component/ike/dataplane/vpp_real_integration_test.go`). The first
half proves against live VPP binary API dumps and then tears down cleanly via
`Close()`:

- **AC-1 & AC-4:** `SetPolicyInterface` resolves the named WAN interface to its
  live `sw_if_index`, verified by `IpsecSpdInterfaceDump` and cross-checked
  against `show interface`.
- **AC-6:** Before any PROTECT entry exists, `IpsecSpdDump` already contains
  all four IKE UDP 500/4500 BYPASS entries for `192.0.2.1`, and operator
  outbound `BYPASS` and inbound `DISCARD` entries installed with `IfIndex: 0`
  land in that same bound WAN SPD.
- **AC-7:** `SetPolicyInterface` rebinds Ze's SPD from `loop0` to `loop1` and
  back; `IpsecSpdInterfaceDump` confirms the previous interface is unbound each
  time.
- **AC-5:** Make-before-break Child SA rekey installs Child SA #1 (`inSA1`,
  `outSA1`) + PROTECT policies (`IfIndex: 0`), installs Child SA #2 (`inSA2`,
  `outSA2`) + PROTECT policies (`IfIndex: 0`) confirming outbound PROTECT
  upserted to `outSA2` while both inbound PROTECT entries coexist
  (`RFC7296-2.8.1-1`), and retires SA #1 via `RemoveSA` alone (without
  `RemovePolicyParams`), confirming VPP's SPD holds one PROTECT per direction
  naming SA #2 and VPP's SA dump no longer holds SA #1.
- **Close teardown:** `Close()` leaves zero Ze SAs, zero Ze SPD entries, no
  SPD, and an unbound WAN interface.

The second half leaves persistent AEAD SAs and outbound PROTECT/BYPASS policies
installed on `loop0` (`IfIndex: 0`) for `vppctl` verification of AEAD salt, ECN
copy flags, and outbound IKE BYPASS priority ordering.
<!-- source: internal/le/test/deployment/vppevidencerun.go -- runIPsec, prepareIPsecInterfaces, parseIPsecProbe, parseIPsecProbeExtended, outboundSPDFault -->
<!-- source: internal/component/ike/dataplane/vpp_real_integration_test.go -- TestVPPRealDataplaneInstalls, realVPPCloseRemovesWhatItInstalled, setupRealVPPContext -->

### Cleartext and AC-10 inbound L4 / UDP 4500 proof

The `ipsec` scenario then runs the inbound packet proof on `pg1`
(`100.64.45.1/24`), holding VPP to RFC 4301 Section 5.2 (AC-8), RFC 3948
Sections 2.1–2.3, and RFC 7296 Section 2.23 (AC-10). RFC 4301 Section 5.2 step
3b: "If there is a match and the packet is to be discarded or bypassed, do so."
A cleartext packet whose selectors match a PROTECT entry arrived without the
protection it was owed, so it is discarded too. SA-less ESP and AH addressed to
the local tunnel end must never match Ze's UDP 500/4500 IKE BYPASS entries,
while UDP 500 IKE, RFC 3948 UDP 4500 NAT-T keepalives (len 9, payload `0xff`),
and UDP 4500 IKE (zero 4-octet non-ESP marker) pass, SA-less ESP-in-UDP drops,
and transit ESP matches operator BYPASS/DISCARD in priority order with DISCARD
winning equal-priority ties.

Upstream VPP fails both AC-8 and AC-10. In `ipsec4-input-feature`
(`src/vnet/ipsec/ipsec_input.c`, FDio/vpp v26.06), upstream inspects only ESP,
AH, and UDP ports 500/4500 (forwarding all other cleartext unjudged), matches
inbound BYPASS/DISCARD by address ranges alone ignoring protocol and L4 ports,
and evaluates BYPASS ahead of DISCARD regardless of priority. The deployment
image boots VPP v26.06 with Ze's patches `0106` and `0109`
(`third_party/vpp-patches-v26.06/README.md`), built by `./le build vpp
deployment` and loaded from the persistent image cache; on a cold cache the run
refuses and names that command. A run with `ZE_VPP_DOCKER_IMAGE` set to
upstream `ligato/vpp-base:26.06-release` fails at `probe-cleartext-protect`
(AC-8) and on the SA-less ESP / AH / UDP 4500 / priority-tie checks (AC-10).

`runCleartextProbe` creates `pg1` with `100.64.45.1/24` and passes
`ZE_VPP_IPSEC_INTERFACE=pg1` to `TestVPPRealCleartextProbe`
(`internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`),
which resolves `pg1` via `SetPolicyInterface` (`iface.ResolveVPPIndex`),
verifies `IpsecSpdInterfaceDump`, and installs with `IfIndex: 0`: two inbound
tunnel-mode AES-256-GCM SAs with `AcceptBothESPForms: true`—SA #1
(`UDPEncap: false`, SPI `0x45450001`, from `100.64.46.1`, PROTECT
`100.64.46.0/24`) and SA #2 (`UDPEncap: true`, UDP ports 4500/4500, SPI
`0x45450002`, from `100.64.52.1`, PROTECT `100.64.52.0/24`)—two inbound entries
toward `100.64.45.0/24` (DISCARD `100.64.47.0/24`, BYPASS `100.64.48.0/24`),
and two overlapping equal-priority inbound transit entries toward
`100.64.50.0/24` (BYPASS `100.64.49.0/24`, DISCARD `100.64.49.128/25`). The
harness resolves both SA runtime indices from `show ipsec sa`, asserts zero
initial counters before injecting traffic, injects one frame per check through
VPP's packet generator, and verifies `show errors`, `show trace`, and per-SA
`show ipsec sa <index>` counters:

| Check | Frame | Owed fate | Owed `ipsec4-input-feature` count and SA counters |
|-------|-------|-----------|---------------------------------------------------|
| `probe-install` | none: `show ipsec all` holds SPD bound to named `pg1` with resolved `sw_if_index` and both SAs at zero initial counters | | |
| `probe-cleartext-protect` | ICMP echo from `100.64.46.10` to `100.64.45.1` | dropped | `IPSec cleartext matched protect` 1 |
| `probe-cleartext-discard` | ICMP echo from `100.64.47.10` to `100.64.45.1` | dropped | `IPSec policy discard` 1 |
| `probe-cleartext-bypass` | ICMP echo from `100.64.48.10` to `100.64.45.1` | forwarded | `IPSec policy bypass` 1 |
| `probe-esp-discard` | SA-less ESP from `100.64.47.10` to `100.64.45.1` | dropped | `IPSec policy discard` 1, `bypass` 0 |
| `probe-esp-discard-reversed` | the same ESP with source and destination exchanged | dropped | `IPSec policy discard` 0, `not matched` 1 |
| `probe-esp-decrypted` | Bare ESP (seq 1) from `100.64.46.1` decrypted by SA #1 (`UDPEncap: false`), carrying an echo from `100.64.46.10` | forwarded | `IPSec policy match` 1, `IPSec decrypted packet` 1; SA #1 `packets` 0->1, `inbound seq` 0->1, SA #2 unchanged |
| `probe-esp-udp4500-decrypted` | UDP 4500 ESP (non-zero UDP checksum, NAT source port `54321`, seq 2) from `100.64.46.1` decrypted by SA #1 (`UDPEncap: false`), carrying an echo from `100.64.46.10` | forwarded | `IPSec policy match` 1, `IPSec decrypted packet` 1; SA #1 `packets` 1->2, `inbound seq` 1->2, SA #2 unchanged |
| `probe-esp-udp4500-zero-csum` | UDP 4500 ESP (zero UDP checksum, source port `4500`, seq 3) from `100.64.46.1` decrypted by SA #1 (`UDPEncap: false`), carrying an echo from `100.64.46.10` | forwarded | `IPSec policy match` 1, `IPSec decrypted packet` 1; SA #1 `packets` 2->3, `inbound seq` 2->3, SA #2 unchanged |
| `probe-esp-cross-form-replay` | UDP 4500 ESP (NAT source port `54321`, seq 1 replaying bare ESP seq 1) from `100.64.46.1` on SA #1 (`UDPEncap: false`) | dropped | `IPSec policy match` 1, `IPSec decrypted packet` 0; SA #1 `replayed` 0->1, `packets` 3, `inbound seq` 3, SA #2 unchanged |
| `probe-esp-udpencap-udp4500` | UDP 4500 ESP (non-zero UDP checksum, seq 1) from `100.64.52.1` decrypted by SA #2 (`UDPEncap: true`), carrying an echo from `100.64.52.10` | forwarded | `IPSec policy match` 1, `IPSec decrypted packet` 1; SA #2 `packets` 0->1, `inbound seq` 0->1, SA #1 unchanged |
| `probe-esp-udpencap-bare` | Bare ESP (seq 2) from `100.64.52.1` decrypted by SA #2 (`UDPEncap: true`), carrying an echo from `100.64.52.10` | forwarded | `IPSec policy match` 1, `IPSec decrypted packet` 1; SA #2 `packets` 1->2, `inbound seq` 1->2, SA #1 unchanged |
| `probe-esp-unmatched` | SA-less ESP from `100.64.51.10` to `100.64.45.1` (no operator rule) | dropped | `IPSec policy not matched` 1, `bypass` 0; SA #1 and SA #2 unchanged |
| `probe-ah-unmatched` | SA-less AH from `100.64.51.10` to `100.64.45.1` (no operator rule) | dropped | `IPSec policy not matched` 1, `bypass` 0 |
| `probe-ike-udp500` | UDP 500 IKE from `100.64.51.10` to `100.64.45.1` | forwarded | `IPSec policy bypass` 1, `not matched` 0 |
| `probe-ike-udp4500-keepalive` | RFC 3948 UDP 4500 keepalive (len 9, `0xff`) to `100.64.45.1` (with SA #2 `UDPEncap: true` installed) | forwarded | `IPSec policy bypass` 1, `not matched` 0 |
| `probe-ike-udp4500-nonesp` | RFC 7296 UDP 4500 IKE (zero 4-octet non-ESP marker) to `100.64.45.1` (with SA #2 `UDPEncap: true` installed) | forwarded | `IPSec policy bypass` 1, `not matched` 0 |
| `probe-esp-udp4500-unmatched` | RFC 3948 UDP 4500 SA-less ESP (non-zero SPI) to `100.64.45.1` | dropped | `IPSec policy not matched` 1, `bypass` 0; SA #1 and SA #2 unchanged |
| `probe-transit-esp-bypass` | Transit SA-less ESP from `100.64.49.10` to `100.64.50.10` | forwarded | `IPSec policy bypass` 1, `discard` 0 |
| `probe-transit-esp-discard-tie` | Transit SA-less ESP from `100.64.49.130` to `100.64.50.10` (equal-priority BYPASS + DISCARD) | dropped | `IPSec policy discard` 1, `bypass` 0 |
| `probe-readback` | none: `TestVPPRealReadbackProbe` runs `ListSAs` and `ListPolicies` against live VPP and `/run/vpp/stats.sock` | verified | `ListSAs(1)` returns `ErrNotSupported`. `ListSAs(0)` matches `vppctl` counters (SA #1 3/216, SA #2 2/144, foreign 0/0) with no key bytes in JSON. `ListPolicies` returns Ze's WAN SPD, with an entry for `::/0`, and foreign SPD `999` (IPv4/IPv6 ranges, port range, PROTECT) |
| `probe-catchall-discard-install` | none: `TestVPPRealCleartextCatchAllProbe` (`stage=discard`) installs `PolicyRoleCatchAll` `SPActionDiscard` at `PriorityUnmatched` on the bound WAN SPD | verified | `ze-vpp-cleartext: catchall-discard-ok` with zero skipped probe tests |
| `probe-catchall-discard` | ICMP echo from `100.64.51.10` to `100.64.45.1` (unmatched, with `PolicyRoleCatchAll` `DISCARD`) | dropped | `IPSec policy discard` 1, `not matched` 0, `bypass` 0 |
| `probe-catchall-bypass-install` | none: `TestVPPRealCleartextCatchAllProbe` (`stage=bypass`) upserts `PolicyRoleCatchAll` `SPActionBypass` over `DISCARD` at `PriorityUnmatched` on the bound WAN SPD | verified | `ze-vpp-cleartext: catchall-bypass-ok` with zero skipped probe tests |
| `probe-catchall-bypass` | identical ICMP echo from `100.64.51.10` to `100.64.45.1` (unmatched, after upserting `BYPASS`) | forwarded | `IPSec policy bypass` 1, `discard` 0, `not matched` 0 |
| `probe-catchall-remove` | none: `TestVPPRealCleartextCatchAllProbe` (`stage=remove`) removes `PolicyRoleCatchAll` via `RemovePolicyParams` | verified | `ze-vpp-cleartext: catchall-remove-ok` with zero skipped probe tests |

A frame check fails when the generator sent no frame, when
`ipsec4-input-feature` did not count the frame's `IPSec pkts received` (one,
two for a decrypted frame whose inner datagram re-enters the node, and one for
`probe-esp-cross-form-replay` because `esp4-decrypt` drops it before inner
re-injection), when the trace shows neither `ip4-lookup` nor `error-drop` after
`ip4-input`, when VPP gave the frame another fate, when a count that names the
deciding rule differs, or when per-SA `show ipsec sa <index>` counters
(`parseVPPSACounters`, `judgeTwoSACounters`) do not match the expected
`tx/rx:[packets:N]`, `inbound seq S`, and `"SA replayed packet":[packets:R]`
deltas on the targeted SA and zero delta on the non-targeted SA (and zero delta
on both SAs for `probe-esp-unmatched` and `probe-esp-udp4500-unmatched`). VPP's
inbound lookup compares the packet's destination with the local range, so the
backend writes an inbound policy's `SPParams.Dst` into the local range and its
`Src` into the remote range (`vppSPDSelector`). Decrypted bare ESP and UDP-4500
ESP frames are built with the SA's key (`decryptedProbePacket`, RFC 4106 nonce
and AAD, RFC 4303 trailer, optional RFC 3948 UDP 4500 header with computed or
zero IPv4 UDP checksum).
<!-- source: internal/le/test/deployment/vppevidencecleartext.go -- runCleartextProbe, runReadbackProbe, parseReadbackProbe, runCatchAllProbe, runCatchAllProbeStage, parseCatchAllStageProbe, judgeCleartextFrame, cleartextProbePacket, decryptedProbePacket, traceFate, vppErrorCount, vppDualFormProbeFrames, vppAC10ProbeFrames, vppCatchAllProbeFrames, findVPPSAIndexBySPI, parseVPPSACounters, judgeTwoSACounters -->
<!-- source: internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go -- TestVPPRealCleartextProbe, TestVPPRealCleartextCatchAllProbe -->
<!-- source: internal/component/ike/dataplane/vpp_real_readback_integration_test.go -- TestVPPRealReadbackProbe -->
<!-- source: internal/test/vppcleartext/vppcleartext.go -- SPI, UDPEncapSPI -->
<!-- source: internal/le/test/deployment/vppiface.go -- readyImage -->
<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppSPDSelector -->

### End-to-end VPP IPsec tunnel proof (`ipsec-vpp-tunnel`)

`runIPsecVPPTunnel` (`internal/le/test/deployment/vppevidenceipsec_tunnel.go`,
`VPPScenarioIPsecVPPTunnel = "ipsec-vpp-tunnel"`) is an opt-in scenario in
`VPP.optInScenarioRuns()`. Select it with `./le test deployment vpp scenario
ipsec-vpp-tunnel`. Keeping it opt-in leaves the 17 default `VPP.scenarioRuns()`
pure-VPP on `KernelCapabilitiesNone()`, so stock Linux runs them with no host
kernel probe. When `ipsec-vpp-tunnel` is selected,
`evidenceKernelCapabilities(steps)` checks
`interoplab.KernelCapabilitiesRequired("ipsec", "ipsec-esp-*",
"ipsec-transform-*")` at pre-flight. `needsNetns(steps)` adds `CAP_SYS_ADMIN`
(never `--privileged`) to the single patched VPP v26.06 container
(`ze-vpp-deployment`, patches `0106`, `0109`, and `0110`).

Both tunnel scenarios, this one and `ipsec-wireguard-vpp-memory`, also need
`net.core.rmem_max` of at least 67108864 on the Docker host. That is the netlink receive
buffer of VPP's Linux control plane, and `ze` refuses to start VPP below it. After the
kernel check, and before the lab looks for an image or starts a container of its own,
`checkReceiveBuffer` reads the limit in a container with its own network namespace, where
`ze` reads it. A lower value ends the run with the value found and this command, whose
guest sets the limit:

```
./le test qemu docker-lab lab "test deployment vpp scenario <name>" timeout 45m
```

A container cannot raise the limit, and the lab does not change the host. A kernel that
hides the limit from containers is not refused, because `ze` cannot read it there either.

The scenario runs two unmodified `ze` daemons in that one container with zero
`ze.test.ike.*` overrides:

- **Ze #1 (VPP gateway initiator, root netns):** starts VPP from the files of the
  cached bundle (`ZE_FOLDER`), because `ze` uses no VPP that is not its own
  ([vpp-direct-start.md](https://github.com/ze-software/ze/blob/main/docs/architecture/vpp-direct-start.md), `doctor-vpp-not-ours`). It runs
  `interface backend vpp` and `vpn ipsec backend vpp` with `interface tap52`, and makes
  the addresses, the route and the Linux side of each port itself. WAN `tap52`
  (`192.0.2.1/24`) reaches the peer over the bridge in netns `ipsec-wire`, LAN `tap51`
  (`10.151.1.1/24`) faces netns `ipsec-lan` (`10.151.1.2/24`), and ephemeral SSH
  serves CLI readback.
- **Ze #2 (Linux kernel XFRM responder, netns `ipsec-peer`):** runs `interface
  backend kernel` and `vpn ipsec backend kernel` on `ipsec-wan0` (`192.0.2.2/24`)
  and dummy `ipsec-dst0` (`10.151.2.2/24`). It requires Ze's `XFRMA_ZE_CAPS`
  runtime kernel.

| Check | What it proves |
|-------|----------------|
| `ikev2-vpp-sa-install` | Real IKEv2 PSK + COOKIE negotiation establishes `branch-1` with non-zero SPIs. `show ipsec sa` resolves both SPIs via `findVPPSAIndexBySPI`. `show ipsec all` holds `tap52` SPD PROTECT, IKE UDP 500/4500 BYPASS, and outbound ESP `tunnel-encap-bypass` policies. |
| `zero-kernel-xfrm` | Ze #1's default netns holds zero Linux XFRM states and zero Linux XFRM SPD policies. `defaultNetnsXFRMFault` permits only wildcard per-socket `socket in`/`socket out` entries from `BypassIKESocket`. |
| `vpp-esp-traffic` | `ping -c 5` from `10.151.1.2` to `10.151.2.2` gets 5/5 replies. VPP outbound SA (`readVPPOutboundSACounters`), VPP inbound SA (`readVPPSACounters`), and both `ipsec-peer` XFRM states match both SPIs with `packets >= 5` and `bytes > 0`. |
| `cli-dataplane-readback` | `show vpn ipsec \| json` reports `counters-known: true` with `packets-in/out >= 5`. `dataplane sa` reports both VPP SAs with `if-id: 0`, null hard limits, `packets >= 5`, and `bytes > 0`. `dataplane policy` reports `spd: "tap52"`, `if-index`, `child-sa`, `ike-bypass`, outbound `tunnel-encap-bypass`, and the four final entries (below). Any other role fails. `dataplane drift` is empty. |
| `peer-removed-clean` | A commit that deletes the peer and keeps `vpn ipsec` removes both SAs, both `child-sa` entries and `tunnel-encap-bypass`. The four `ike-bypass` and the four final entries belong to the interface and stay. VPP is the same process. |
| `teardown-clean` | A commit that deletes `vpn ipsec` leaves no SA, no SPD and no binding on `tap52` (`vppIPsecCleanFault`). VPP is the same process. |
| `vpp-ends-with-ze` | The VPP that Ze #1 started is gone once Ze #1 stopped. |

**The final entries.** Ze ends its SPD with the entry that `vpn ipsec unmatched` configures.
VPP looks up inbound and outbound packets apart, and IPv4 and IPv6 apart, and has no lookup
of its own for forwarded packets. So the policy listing MUST hold exactly four rows with the
role `catch-all`: `in` and `out`, each for `0.0.0.0/0` and for `::/0`. Each has the action of
the configuration (here `bypass`), every protocol and port, and the priority 4294967295. Every
other row has a lower number, so it is matched first. An absent, doubled or different final
entry fails, and so does an IPv6 one that reads as IPv4.

**Why the scenario stays beside `ipsec-wireguard-vpp-memory`.** That one sets up the same
tunnel, and kills `ze` at its end. Only this one shows what `ze` removes. Without systemd a
`ze` that stops ends its VPP too, so VPP can be asked nothing afterwards. That is why two
commits judge the removal before the stop. No run has reached them yet.

**Eight scenarios still start a VPP of their own**, which `ze` refuses, so they cannot pass
until they start VPP through `ze`: `ipsec`, `fib-stale-sweep`, `traffic-interface-class`,
`traffic-protocol-class`, `traffic-dscp-class`, `traffic-multi-class`, `firewall-acl` and
`firewall-nat44` (`isExternalVPPScenario`).

<!-- source: internal/le/test/deployment/vppevidenceipsec_tunnel.go -- runIPsecVPPTunnel, startIPsecTunnelLab, vppIPsecTunnelGWConfig, vppIPsecTunnelPeerConfig, defaultNetnsXFRMFault, vppIPsecCleanFault -->
<!-- source: internal/le/test/deployment/vppevidenceipsec_policy.go -- ipsecTunnelFinalEntriesFault, ipsecTunnelPeerGoneFault -->
<!-- source: internal/le/test/deployment/vppevidenceipsec_teardown.go -- proveIPsecTunnelEnd, sameVPPFault, vppEndedFault -->
<!-- source: internal/component/ike/engine/unmatched.go -- spdFamilies, omitsCatchAllForward -->
<!-- source: internal/le/test/deployment/vppevidence.go -- optInScenarioRuns, needsNetns, evidenceKernelCapabilities -->
<!-- source: internal/le/test/deployment/vppevidencereceivebuffer.go -- checkReceiveBuffer, receiveBufferFault -->
<!-- source: internal/le/test/deployment/vppevidencescenarios.go -- VPPScenarioIPsecVPPTunnel -->
<!-- source: internal/le/test/deployment/vppevidencecleartext.go -- findVPPSAIndexBySPI, parseVPPSACounters, parseVPPOutboundSACounters -->

### Tunnels through a VPP that ze starts from memory (`ipsec-wireguard-vpp-memory`)

**Status, 2027-01-02:** the whole run passed on amd64 against real VPP v26.06 in the guest.
That CPU had no AES instructions, so `crypto-handler` had nothing to compare there.

`./le test deployment vpp scenario ipsec-wireguard-vpp-memory` builds a `ze` that
carries the cached VPP bundle and runs it without `ZE_FOLDER`, so VPP starts from
memory ([vpp-direct-start.md](https://github.com/ze-software/ze/blob/main/docs/architecture/vpp-direct-start.md)). It is opt-in, because it needs
IPsec, WireGuard and Ze's `XFRMA_ZE_CAPS` in the host's kernel. Two images must be there:
`ze-vpp-deployment` in the image cache, and `ze-vpp-memory`, which the run builds.

| Container | What it gets |
|-----------|--------------|
| `ze`, VPP and the Linux peer | `NET_ADMIN`, `NET_RAW` and `SYS_ADMIN` (for `ip netns`), `/dev/net/tun`, `/dev/vhost-net`, writable network sysctls. No `--privileged`, no other device, and not the checkout, where earlier runs left files of VPP |
| `vppctl` | The run folder of VPP, and no capability. The first container has no `vppctl`, because that is a file of VPP |

The DPDK plugin is off, because it probes the network cards of the host. VPP uses
`hugepage-size default`, so the host reserves no huge pages.

A bridge in the namespace `ipsec-wire` joins VPP and the peer, and `tcpdump` listens
there. On the peer's own device Linux shows each packet again after it is decrypted,
and that would look like cleartext.

| Check | What it proves |
|-------|----------------|
| `vpp-from-memory` | `/proc/<pid>/exe` of VPP is `/memfd:vpp (deleted)`. It maps no file of a drive except `libgcc_s.so.1`. `start-check` is about that process and says `usable` |
| `no-vpp-file-on-disk` | No file of the container has the SHA-256 of a program or library of the bundle |
| `crypto-engines` | VPP lists each engine of the bundle. The report holds the whole answers to `show crypto engines` and `show crypto handlers` |
| the first four checks of `ipsec-vpp-tunnel` | The AES-GCM tunnel, by the same producer |
| `both-tunnels-both-ways` | Pings from each side cross each tunnel. The XFRM and `wg show` counters of the peer advance in each direction, and so do those of VPP. VPP numbers its WireGuard interfaces itself, so the lab finds the one of `ze` by the tag `ze:wg0` that `ze` writes |
| `no-cleartext` | The cable carried ESP and WireGuard both ways, and no packet with an address of a protected network. ESP inside UDP port 4500 counts as ESP, and the report says how many packets used it |
| `capture-shows-cleartext` | The control: a ping outside both tunnels shows in the same capture, both ways |
| `vpp-tries-each-ipsec-entry` | VPP encrypts a ping although four operator entries for other protocols stand before the tunnel entry with the same addresses. The Facts say that VPP passes over such a tunnel entry when both are in one group of four. The lab first reads in VPP that they are. A failure does not stop the run |
| `vpp-forwards-without-ze` | `ze` gets `SIGKILL` while a ping runs through each tunnel. No ping is lost, VPP is the same process, and new packets cross both ways |
| `ipsec-after-ze-killed` | A new `ze` starts beside that VPP on the same configuration (below) |
| `ipsec-after-ze-killed-beside-entries` | The same once more, with the four operator entries. This check kills `ze` itself. It runs only when the one before it passed |
| `ipsec-plugin-restart` | `ze request plugin restart ike` under traffic in both tunnels, with `unmatched bypass`. The IPsec tunnel comes back with new SAs in the same VPP process, and no packet of a protected network is on the cable in the clear. It runs only when the two before it passed |
| `ipsec-deleted-under-traffic` | A commit deletes `vpn ipsec` while `ze` runs on, and the traffic outside the tunnel goes on (below). It runs only when the three before it passed |
| `crypto-handler` | On a CPU with AES instructions VPP does not use OpenSSL for AES-GCM of any key size that ESP can use, for encryption and decryption, and for packets in one buffer and in a chain. A missing row or another layout of `show crypto handlers` fails. It is the last check, so its failure hides no other |

The limits of `vpp-forwards-without-ze`:

| Limit | Why |
|-------|-----|
| No packet of 900 may be lost in either tunnel | A busy host delays a packet and does not lose it. VPP that stopped or started again loses each packet sent meanwhile, one every 0.1 s |
| The pings last 90 s | The commands before the kill are slow in a guest. The `ze` of the peer declares the killed one dead 120 s after a probe without an answer, and then removes the tunnel, so the pings have to end before that |
| At least 20 s of them follow the kill | Less would prove little. A lab too slow for it ends with an error that gives no verdict |

**A `ze` that comes back (`ipsec-after-ze-killed`).** The configuration has `unmatched bypass`,
so a packet that no rule stops leaves in the clear and the capture shows it. The order is:

1. The capture of the cable starts, and then a ping of 10 packets a second through each tunnel.
   Both run until the check ends.
2. A new `ze` starts on the same configuration.
3. The lab asks `show doctor` and `show vpn ipsec` until the tunnel has new SAs, for at most 60 s.
   It stops at once when VPP is another process, or when `ze` reports that it has no SPD on
   the WAN interface (`doctor-ipsec-spd-interface-conflict` or
   `doctor-ipsec-spd-interface-unresolvable`).
4. Pings from each side cross each tunnel, and every counter advances.
5. VPP is the same process and holds one SPD, bound to `tap52` alone, and the two new SAs and
   no other. `show doctor` reports neither code.
6. The capture shows both tunnels both ways and no packet of a protected network in the clear.
   It is judged also when an earlier step failed, and cleartext is then named first.

The check fails for as long as `ze` does not take over the SPD of the `ze` that was killed.
VPP takes one SPD for each interface and refuses the second one. The report says so, with the
message of `ze`. It passed on 2 January 2027, and so did `ipsec-after-ze-killed-beside-entries`.

**A restart of the plugin (`ipsec-plugin-restart`).** VPP forwards on while the plugin `ike` is
away, so its rules have to stay in VPP until the next engine has its own in. The check reuses
the steps above: the pings and the capture run to the end, the tunnel has to have new SAs within
60 s, VPP is the same process and holds one SPD and the two new SAs alone, and the capture
decides. It needs no systemd. Before Ze kept its rules in VPP, two clear packets were on the
cable. With them the check passed on 2 January 2027. `ze request restart` needs the guest with
systemd ([below](#a-tunnel-around-a-restart-of-ze-with-systemd-vpp-unit)).

**A commit that deletes `vpn ipsec` (`ipsec-deleted-under-traffic`).** VPP drops each outbound
packet that no entry of a bound SPD matches. So Ze has to take the SPD off the interface before
it empties it, or nothing leaves the WAN any more. A ping runs through each tunnel, and a third
one of 900 packets, one every 0.1 s, runs to `10.151.9.2` outside both. Then the lab commits the
configuration without the block:

1. VPP is the same process, and holds no SPD, no binding and no SA.
2. The third ping lost at most 10 packets, which is one second. It counts both directions.
3. A second capture shows that what the tunnel carried now leaves in the clear, because VPP
   judges no packet without an SPD. No ESP leaves, and the WireGuard tunnel goes on.

On 2 January 2027 this check passed in the VPP lab (at commit `b552b7dddb`: 0 clear
packets of the protected networks, 29 of 29 control echoes, and VPP holds no SPD or SA after
the deletion). With `rulesStay` replaced by `rulesGo` on purpose in the Debian 13 systemd
guest, `ipsec-after-planned-restart-systemd` failed with a 5.283 s pause without control
packets and 1 clear packet at +6.381 s, confirming that taking the SPD off its interface after
emptying it caused the 5.3 s pause.

`./le test deployment vpp scenario vpp-memory-without-readlink` is the run that shows
what an unanswered `readlink` does. Its `ze` embeds a copy of the library in which one
letter of the exported name `readlink` is changed, so the call goes to the C library.
VPP then finds no crypto engine and says nothing. The check `no-engine-without-readlink`
passes when `ze` refuses that VPP under `doctor-vpp-module-missing`, names every engine,
and runs on.

<!-- source: internal/le/test/deployment/vppevidencememory.go -- runMemoryTunnels, prove, forwardsWithoutZe, runMemoryWithoutReadlink -->
<!-- source: internal/le/test/deployment/vppevidencepluginrestart.go -- pluginRestarts, judgePluginRestart -->
<!-- source: internal/le/test/deployment/vppevidenceipsecdelete.go -- deletesIPsec, judgeIPsecDeleted, deletedTunnelFault, controlPingFault -->
<!-- test: internal/le/test/deployment/vppevidenceipsecdelete_test.go TestDeletedTunnelFault, TestControlPingFault -->
<!-- source: internal/le/test/deployment/vppevidencememoryreturn.go -- zeComesBack, zeComesBackBesideEntries, comeBack, triesEachEntry, memoryOperatorEntries -->
<!-- source: internal/le/test/deployment/vppevidencememoryreturnjudge.go -- spdConflictFault, tunnelBackFault, oneSPDFault, tunnelSAsOnlyFault, returnWireFault, sharedGroupPosition, skippedEntryFault -->
<!-- source: internal/le/test/deployment/vppevidencememorybuild.go -- runFromMemory, memoryContainerSpec, hideReadlink -->
<!-- source: internal/le/test/deployment/vppevidencememoryjudge.go -- memoryStartFault, vppFilesOnDisk, parseVPPCryptoHandlers, cryptoHandlerFault, wireEncryptedFault, killTimeFault -->

### A tunnel around a restart of Ze with systemd (`vpp-unit`)

**Status, 2027-01-02:** both checks passed in the Debian 13 guest on amd64, with no clear packet,
while VPP carried the tunnel on for the seconds without Ze. The first run found that the packaged
Ze had no address on a port of VPP: the unit of VPP held `CAP_IPC_LOCK`, which the unit of Ze
lacks, so Linux did not let Ze read the network namespace of VPP. The unit of VPP no longer has
it.

With systemd, VPP has a unit of its own and runs on when Ze restarts. A container has no
systemd, so `./le test qemu vpp-unit` asks the question in a guest. For each distribution it
boots one more guest from the clean image, before the guest of its other checks. So a failure
there cannot hide these checks, and their verdict is printed at once. `guest debian` or
`guest ubuntu` takes one distribution. No option selects the IPsec checks alone.

| Check | What happens to Ze |
|-------|--------------------|
| `ipsec-after-planned-restart-systemd` | `ze request restart`. Ze ends with status 75 and systemd starts it again, after the 5 s of `RestartSec` |
| `ipsec-after-ze-killed-systemd` | `SIGKILL`. systemd starts Ze again after the same time |

The networks, the addresses, the configuration of Ze with `unmatched bypass`, and the judges of
the SPD and the SAs are those of the lab above, without WireGuard. This is different:

| In the guest | Why |
|--------------|-----|
| Ze is the DEB package: `ze.service` as the user `ze`, and VPP from memory in `ze-vpp@<release>.service` | It is what an operator has |
| The peer is the strongSwan of the distribution, in the namespace `ipsec-peer` | The guest runs the kernel of its distribution. Ze installs no Child SA in a kernel without `XFRMA_ZE_CAPS`, so a second Ze cannot be the peer |
| A last outbound policy of the peer drops what it would send to the LAN outside the tunnel | An answer of the peer to a clear packet would count as a second leak. Each clear packet of a protected network comes from VPP |
| `tcpdump`, strongSwan and `polkitd` come from the package archive | The images lack some of them. The guest needs the network for it |

Each check does this:

1. The tunnel is up and answers 5 of 5 pings.
2. The capture of the cable starts. Then two pings of 10 packets a second run from the LAN until
   the end: one through the tunnel, and the control to `10.151.9.2`, which no tunnel covers.
3. Ze ends. The guest writes down when the command began, when the process was gone, and when
   systemd had the next one.
4. The tunnel has to have two new SAs within 90 s, and answer 5 of 5 pings. VPP has to be the
   same process all the time.
5. VPP holds one SPD, bound to `tap52` alone, and the two new SAs and no other. `show doctor`
   reports no conflict.
6. The capture is judged, also when an earlier step failed. A clear packet of a protected network
   is named first, with the count, and with its time after the command.

The control decides whether the capture proves anything. While no Ze runs, it has to show at
least 5 control packets each way, and never 2 s without one from VPP. Otherwise VPP forwarded
nothing, or the capture had stopped, and the check fails with "the check proves nothing".

The checks do not prove that no packet of the tunnel is lost: the report says how many ESP
packets crossed while no Ze ran. They also say nothing about a restart of VPP or a network card.

<!-- source: internal/le/test/qemu/vppunitipsec.go -- proveVPPUnitIPsec, setUp, restart, comesBack -->
<!-- source: internal/le/test/qemu/vppunit.go -- runOneVPPUnitGuest, inVPPUnitGuest -->
<!-- source: internal/le/test/deployment/vppevidenceguest.go -- GuestTunnel -->
<!-- source: internal/le/test/deployment/vppevidenceguestjudge.go -- WireFault, readGuestWire, controlFault -->
<!-- test: internal/le/test/deployment/vppevidenceguest_test.go TestGuestWireNamesEachLeakWithItsTime, TestGuestWireNeedsItsControl -->

## Real VPP failure lifecycle and FRR interop proofs (`vpp-lifecycle`)

`./le test deployment vpp-lifecycle run` (accepting one or more `scenario <name>` filters via `SelectScenarios`) exercises Ze's real VPP v26.06 failure-lifecycle recovery, protocol rebinding, systemd supervision, and privilege boundaries across sixteen named scenarios under `internal/le/test/deployment/vpplifecycle/`:

### Docker `exec` lifecycle proofs (Stage 8A)

Single-router topology with `peerA` and `peerB` containers bridged across a real `ze-vpp-deployment` (`exec`) dataplane:

| Scenario | What it proves |
|----------|----------------|
| `vpp-freeze-short` | `SIGSTOP` shorter than `alive-time` leaves VPP `Ready`, preserves PID, emits zero lifecycle loss events, and avoids packet loss beyond the freeze window. |
| `vpp-freeze-adopt` | `SIGSTOP` past `alive-time` triggers `vpp/lost`, then `SIGCONT` before `verify-time` adopts the same VPP PID (`vpp/adopted`), replays 200 static routes with zero `ip_route_v2_dump`, and resumes forwarding. |
| `vpp-port-after-api` | Opening VPP's API socket before a configured `os-name` port appears defers `doctor-vpp-port-absent` and binds addresses plus forwarding as soon as the port appears (both at startup and after restart). |

### Docker FRR interop proofs (Stage 8B)

Two-router topology pairing Ze + real VPP against FRR 10.7.1 (`bgpd`, `ospfd`, `ospf6d`, `isisd`, `ldpd`, `bfdd`) plus an external FRR watcher for withdrawal verification:

| Scenario | What it proves |
|----------|----------------|
| `vpp-igp-adjacency-frr` | Baseline OSPFv2, OSPFv3, IS-IS, LDP, and BFD sessions come up over VPP LCP TAPs with full route exchange before any loss. |
| `vpp-restart-ldp-bfd-frr` | Killing VPP inside and beyond the 15 s LDP session hold shows BFD dropping at its detection timer and returning cleanly while LDP holds or re-establishes without restarting Ze. |
| `vpp-freeze-restart-frr` | Freezing VPP past FRR's hold/dead timers ends the frozen VPP via pidfd (`vpp/reconnected`), rebuilds OSPFv2, OSPFv3, and IS-IS without Ze emitting `down`, and re-opens BGP with GR `F=0` (`[RFC5880-6.8.15-1]`). |
| `vpp-crash-rebind-frr` | Killing VPP outside Ze and recovering inside FRR's protocol timers rebinds OSPFv2, OSPFv3, IS-IS, and LDP onto recreated LCP TAPs with zero FRR adjacency flap and preserved Interface/Circuit IDs. |
| `vpp-freeze-timers-frr` | While VPP is `SIGSTOP`-frozen past detection/hold limits, FRR expires BFD and BGP independently on its configured timers before recovery completes. |
| `vpp-withdraw-frr` | Preventing VPP restart across the recovery deadline triggers `vpp/withdrawn` and withdraws VPP connected/BGP routes from external FRR peers until VPP restarts and `vpp/recovered` restores them automatically. |

### Debian 13 KVM `systemd` and `A-19` privilege proofs (Stage 8C)

Shared warm Debian 13 (Linux 6.12) QEMU/KVM guest (`systemdMemoryMiB = "6144"`, 4 vCPUs, 512 x 2 MiB hugepages, Intel IOMMU enabled) running the installed portable `vpp-bundle.tar.zst` under unprivileged `User=ze`:

| Scenario | What it proves |
|----------|----------------|
| `vpp-full-table-dump` | Preloads 1,000,000 IPv4 routes across 600 VRF tables (`poll-sleep 5ms`), restarts `ze.service` beside the live `ze-vpp@26.50.31.service`, and proves `fib-vpp` `markStale` (`ip_route_v2_dump`, 4.494 s) outlasts `alive-time=2s` under long-read accounting without false loss or PID change. |
| `vpp-systemd-boot` | Verifies inactive `ze-vpp@26.50.31.service` start (`start-method=systemd`), same-manifest adoption (`InvocationID`/`MainPID` unchanged), Ze stop leaving VPP active, and strict stop-before-start planned upgrade from `ze-vpp@26.50.30.service` (modified manifest SHA-256) with zero `vpp/lost`. |
| `vpp-systemd-restart` | Exercises `Restart=no`, live drop-in reload to `Restart=always` (`NRestarts` tracking without restarting Ze), and `StartLimitBurst=2` (`start-limit-hit` / failed) `reset-failed` + start recovery. |
| `vpp-systemd-outside-unit` | Distinguishes a Ze-started VPP outside `ze-vpp@<release>.service` (`doctor-vpp-outside-unit`, used while healthy, killed via pidfd when frozen) from a root-owned outside-unit VPP (never signaled; deadline withdraws cleanly). |
| `vpp-systemd-not-ours` | Starts a foreign non-Ze VPP on `/run/ze-vpp/api.sock`, asserts `doctor-vpp-not-ours` with zero programming or signals (`api trace dump`), and proves automatic `ze-vpp@26.50.31.service` takeover once the foreign VPP stops. |
| `vpp-systemd-rights` | Confirms `ze.service` runs with zero `CAP_KILL`, refuses live `commit now` enabling VPP when polkit rules are hidden or `User=root` is overridden in a unit drop-in, verifies `/run/ze-vpp/start-record` `pidfd_inode` and `manifest_sha256`, and proves `kill -STOP` recovery via pidfd. |
| `vpp-cap-ipc-lock` | Proves assumption `A-19` under `exec` mode (`TemporaryFileSystem=/run/systemd`) as `User=ze` with `LimitMEMLOCK=infinity` and `CapEff=0000000000003000` (zero `CAP_IPC_LOCK`), both with 2 MiB hugepages and with an emulated IOMMU `virtio-pci` NIC bound to `vfio-pci` forwarding ICMP pings over LCP TAP `zedpdk0`. |

<!-- source: internal/le/test/deployment/vpplifecycle/report.go -- AllScenarios, SelectScenarios -->
<!-- source: internal/le/test/deployment/vpplifecycle/docker_lab.go -- newExecLab -->
<!-- source: internal/le/test/deployment/vpplifecycle/exec_scenarios.go -- runFreezeShortScenario, runFreezeAdoptScenario, runPortAfterAPIScenario -->
<!-- source: internal/le/test/deployment/vpplifecycle/frr_scenarios.go -- runIGPAdjacencyFRRScenario -->
<!-- source: internal/le/test/deployment/vpplifecycle/frr_scenarios_recovery.go -- runRestartLDPBFDFRRScenario, runFreezeRestartFRRScenario, runCrashRebindFRRScenario, runFreezeTimersFRRScenario, runWithdrawFRRScenario -->
<!-- source: internal/le/test/deployment/vpplifecycle/fulltable_scenario.go -- runFullTableDumpScenario, runSystemdFullTableDump -->
<!-- source: internal/le/test/deployment/vpplifecycle/systemd_guest.go -- systemdGuestPool, writeSystemdCidataISO -->
<!-- source: internal/le/test/deployment/vpplifecycle/systemd_scenarios.go -- runSystemdBootScenario, runSystemdRestartScenario, runSystemdOutsideScenario, runSystemdNotOursScenario, runSystemdRightsScenario, runCapIPCLockScenario, runCapIPCLock -->

## Live Interop Tests (`test/interop/`)

Each scenario runs Ze and one or more peer daemons in Docker containers on a shared
network (`172.30.0.0/24`), establishes real BGP sessions, and asserts correct behavior
via each daemon's native CLI.

### How It Works

The native `internal/le/interoplab/bgp` package discovers scenario directories in
`test/interop/scenarios/`. Before any scenario, the shared `interoplab.Suite`
engine probes the Docker daemon ("The Docker probe" below), reports what a
killed earlier run left behind ("Crash-safe teardown"
below), runs the lab's preflight (which stages ze and le, and runs le's start
probe: "The start probe" below), checks the Docker daemon's kernel with that
ze ("The Docker host kernel check" below), and builds the images. For each
scenario it then:

1. Creates an isolated Docker network, after refusing an existing container or
   network of the same name that this process did not create.
2. Starts Ze and the peer daemons declared by the scenario's config files,
   in the order `scenarioPeers` lists them.
3. Waits for each peer's declared readiness probe before it starts the next.
4. Runs the scenario's typed checker from the package-local BGP registry,
   recording every call it makes to the lab ("Recording and replaying a
   checker" below).
5. Tears down the containers and the network this scenario created, including
   after setup or checker failure and after a Ctrl-C or SIGTERM, which cancel
   the run rather than end the process. A resource is recorded for teardown
   only once its create succeeds, or for a container once its `docker create`
   or `docker start` was issued and failed for a reason other than the daemon
   refusing the name as taken (`ContainerMayExist`): the daemon may have
   created it. A failure
   before docker ran (an address, a mount or an AppArmor option the wrapper
   could not render) records nothing. So a name the pre-clean refused, one
   another run took first, or one never created is never removed. `Docker.CreateNetwork` refuses a
   network name that already exists rather than join it. A SIGKILL, a lost
   machine or a panic runs no teardown. The next lab start reports the leftovers.
   The explicit `./le test integration clean` command can remove them.
<!-- source: internal/le/interoplab/lab.go -- Suite.Run, Lab.preClean, Lab.cleanup, createdResources -->
<!-- source: internal/le/interoplab/docker.go -- Docker.CreateNetwork, ContainerMayExist, containerNameTaken -->
<!-- source: internal/le/test/integration/actions.go -- nativeRunner, signalContext -->

A detached container, a lab peer or a `Docker.RunDetached` one, starts in two
steps with a bound each: `docker create --pull=never` under
`dockerCreateTimeout` (2 minutes), then `docker start <name>` under
`dockerStartTimeout` (2 minutes). The create covers the name, the read-write
layer and, on a daemon that keeps images in containerd, the unpack of a freshly
built image; the start covers the network attach at the declared address, the
mounts, the security profile and the runtime's task. Until 2026-11-29 one 60 s
`docker run -d` bound covered both, and with no `--pull` flag a pull of a
missing image too; it ended a BGP peer start twice on an idle Linux server
(`bgp-med-ibgp-ordinary-post-selection-removal-gobgp`, `bgp-routes-from-bird`)
where a rerun passed, and nothing said which step was slow. The bounds exist
to catch a wedged daemon, so they are generous, and every lab peer that starts
logs both times on the suite's progress sink:

```
interop: bgp-routes-from-bird: peer bird started: docker create 412ms, docker start 1.873s
```

A full suite run on the server gives the measurement the bounds are sized
from. A create never pulls: the suite builds or pulls every image before its
scenarios start (`Suite.prepareImages`, or `Suite.preparePeerImages` for a
selector run), and every `RunDetached` caller prepares its image first (the
deployment proofs' `ensureImage`, `labtest.Start`, and the perf runner's
builds and `readySenderImage`, which pulls the sender's `alpine` image under
the pull's own bound when the daemon lacks it). So an absent image fails at
once with docker's "No such image", and the error says the create never pulls
and names `docker image inspect <image>`. A step that fails names the step,
how long it ran, the container and the image; one that hit its bound adds
that the bound catches a wedged daemon and the commands that inspect it
(`docker container inspect <name>`, `docker events --since 15m --filter
container=<name>`) and `./le test integration clean`. `Lab.Start`, which
restarts a stopped peer, runs under `dockerStartTimeout` as well.
<!-- source: internal/le/interoplab/docker.go -- dockerCreateTimeout, Docker.createAndStart, containerPhaseError -->
<!-- source: internal/le/interoplab/lab.go -- Suite.runScenario -->
<!-- source: internal/test/perfrunner/run.go -- Runner.readySenderImage -->

An exact BGP-lab scenario selector, whether passed explicitly or through
`INTEROP_SCENARIO`, changes image preparation to the selected peers' dependency
closure. After the network is created and dynamic configuration preparation has
returned its final peers, `Suite.preparePeerImages` matches their logical image
names against the suite's existing declarations. It builds Ze and pulls the
actual FRR reference those peers use, including a scenario-specific version pin,
without preparing unrelated BIRD, Kea or other peer images. An undeclared image
or a failed dependency fails the scenario before any peer starts; an optional
image failure affects only scenarios that depend on it. Successful builds are
shared within the run and their owned retention tags are released once, including
after setup failure or cancellation. The selected-image progress line follows
the scenario's `running` line. Without a selector, the lab retains the eager
full-suite image preparation described above; the kernel probe, binary staging
and deadlines are unchanged.
<!-- source: internal/le/interoplab/images.go -- peerImageBuilds, Suite.preparePeerImages -->
<!-- source: internal/le/interoplab/bgp/run.go -- suiteFor -->

### The start probe

A staged binary can build and still fail to start. On 2026-11-10 every le
process panicked at start on a help line over the 60-character limit (commit
`c77a8dd2f3`). The cross-compile passed, so the preflight passed, and every
helper container that runs le (speaker, relay, injector) then failed its
readiness wait. Four scenarios failed one after another, each after its image
build, before anyone saw that no scenario had reached its checker.

A `LabBinary` may declare a `StartProbe`: the arguments the staged binary is
started with once, right after its build. `StageBinaries` runs it in a
one-shot `alpine:3.24.3` container through `RunOneShot`, with the binary
mounted read-only at `/lab/<name>`. The file keeps its declared name because
cmd/ze selects its personality from that name. The container is built the
same way as the kernel probe's (`stagedBinaryContainer`), so a darwin host
runs the linux binary, and a probe that is cut short is removed by name.

Every lab that stages le declares `linuxle.StartProbe`, which is `le help`.
le runs its registration checks before it reads its first word
(`leroot.DispatchWithStartup`), so `help` reaches the check that panicked,
and `help` needs no checkout. A binary that declares no probe is not run: a
staged daemon needs a config to start, and the kernel check already runs the
staged ze.

A probe that exits non-zero, or that Docker cannot run to an exit, stops the
preflight before any image build. The refusal names the binary, its output
path, the probe argv, the exit status and the first twelve lines of its
stderr, then the fix: correct the start failure the stderr names, and run
`./le test integration <lab>` again. Each probe prints one progress line with
its verdict and elapsed time:

```
interop: start probe le (`le help`): pass (<elapsed>)
```
<!-- source: internal/le/interoplab/zebuild_probe.go -- probeBinaryStart, startProbeRefusal, startProbeStderr -->
<!-- source: internal/le/interoplab/kernelcheck.go -- stagedBinaryContainer, kernelProbeContainer -->
<!-- source: internal/le/interoplab/zebuild.go -- LabBinary, StageBinaries, stageBinaries -->
<!-- source: internal/le/linuxle/linuxle.go -- StartProbe -->

### Crash-safe teardown

Every container, one-shot container (the kernel probe included), network and
built image the wrapper (`interoplab.Docker`) creates carries owner labels, all
from one helper, `ownerIdentity.labelArguments`:

| Label | Value |
|-------|-------|
| `ze.lab` | `1`, the marker required by every cleanup verdict |
| `ze.lab.run` | a random id unique to the creating process |
| `ze.lab.launch` | an optional inherited id from the parent that launched the creating process |
| `ze.lab.pid` | the creating process's pid |
| `ze.lab.pid-start` | that pid's start token, which changes when the pid is reused (`procscan`) |
| `ze.lab.boot-id` | the client machine's boot id |
| `ze.lab.machine-id` | the client machine's id (`/etc/machine-id`, or the Mac's IOPlatformUUID) |
| `ze.lab.started` | when the run started, RFC 3339 |
| `ze.lab.purpose` | the creating command line, for the operator |
| `ze.lab.kind` | the object the create made: `container`, `network` or `image` |
| `ze.lab.uid` | the creating process's uid |
| `ze.lab.os` | the client's operating system, as Go names it (`linux`, `darwin`) |
| `ze.lab.pid-ns` | on Linux, the inode of the creating process's pid namespace (`/proc/self/ns/pid`). Absent on macOS, which has no pid namespace |
<!-- source: internal/le/interoplab/orphans.go -- labelMarker, ownerIdentity.labelArguments -->

A container inherits the labels of its image, so one a person starts by hand
from a lab-built image carries the builder's owner labels with `ze.lab.kind`
`image`. The wrapper sets the kind on every create, overriding the inherited
one, and the cleanup judges a resource only when its kind label names the
object it is: such a container is kept and reported as carrying image labels
only, not created by a lab run.
<!-- source: internal/le/interoplab/orphans.go -- ownerJudge.judge, resourceKind.labelValue -->

Every owner fact is read on the client, the machine running `le`, never from
the daemon: on a Mac the daemon runs in a VM whose pids are not the Mac's.
<!-- source: internal/le/interoplab/orphans.go -- processIdentity, readHostFacts -->

Automatic startup only inspects leftovers and reports a dry cleanup preview.
A same-name container or network is reclaimed only when every owner label equals
this process's own labels. An exited foreign owner still causes a name refusal.
<!-- source: internal/le/interoplab/lab.go -- Suite.Run, Lab.preClean -->
<!-- source: internal/le/interoplab/orphans.go -- ownerIdentity.created, Docker.claimName -->

A parent that launches test children passes `Docker.ChildEnvironment` to each
child and uses the same client for `Docker.CleanupOwnedOrphans` after they exit.
The private bootstrap variable `ZE_LAB_LAUNCH` carries the parent's launch id.
Descendants keep that id but generate their own `ze.lab.run` and process labels.
The owned cleanup filters and rechecks `ze.lab.launch` before the ordinary owner
checks below. It retains resources with no launch label or another launch id.
<!-- source: internal/le/interoplab/run_identity.go -- Docker.ChildEnvironment, ownerIdentity.launchIdentity -->
<!-- source: internal/le/interoplab/orphans.go -- processIdentity, Docker.CleanupOwnedOrphans, Docker.sweepOne -->

This attributes cooperating children to their launcher. It does not protect
against copied labels or isolate suites within one launch.
<!-- source: internal/le/interoplab/run_identity.go -- Docker.ChildEnvironment, ownerIdentity.launchIdentity -->
<!-- source: internal/le/interoplab/orphans.go -- processIdentity, Docker.CleanupOwnedOrphans, Docker.sweepOne -->

The explicit `Docker.CleanupOrphans` removes a labeled resource only when its owner is
provably gone. Every path to "gone" first requires the owner's machine id,
operating system, uid and pid namespace to equal this client's: a client in
another pid namespace (a devcontainer mounting the host's `docker.sock`) or
under another uid (a `/proc` mounted `hidepid=2`) sees a live owner's pid as
absent. Then one of three paths proves it: the same boot with the pid absent;
the same boot with the pid held by a process with another start token; or
another boot id with the owner started before this machine booted (`btime` in
`/proc/stat`, `kern.boottime` on macOS). A pid held by a process that has
exited and is not yet reaped (a zombie, `Z` or `X` in `/proc/<pid>/stat` or in
`ps -o state=`) is absent: the `go test` child a docker-peers Ctrl-C kills is
one until `le` reaps it, and it owns nothing. An owner under another boot id that
started after this boot is a cloned machine sharing the machine id, which may
still be running, so it is kept. It removes containers, then networks, each by
the id the labeled listing gave, then the run-owned `ze-interop-retained:` tag
by its name (`Docker.ReleaseImage`). Removing a tag by name untags only that
reference, never the image another tag holds, and only a tag in the
`ze-interop-retained` repository is a candidate, so the shared cache tag is
never named.
Everything else is kept and reported with its reason and the command that
resolves it: an owner still running, an owner on another machine (run the
cleanup there), in another pid namespace (run it there) or under another uid
(run it as that uid), labels it cannot read, a boot time it cannot read, or a
network another run's container is still attached to. An unlabeled resource, a volume and the shared cache tag
that `NO_BUILD=1` reuses are never candidates.
<!-- source: internal/le/interoplab/orphans.go -- Docker.CleanupOrphans, ownerJudge.judge, Docker.removeResource -->
<!-- source: internal/le/procscan/procscan.go -- Lookup, parseProcStat, exitedState -->

A container or network removal has two minutes (`dockerRemoveTimeout`), because a
loaded daemon can take more than 30 s for one, and a scenario that passed MUST NOT
be reported failed for a container that was only slow to go. A removal call that
fails, or that outlasts its client bound while the daemon completes it, is not
reported failed on its own say. The wrapper inspects that exact resource again
under the 30 s command bound (`Docker.confirmRemoval`): gone is "removed", still
present is "failed" with the removal's error, and an inspect that fails too is
"unknown", naming both errors.
<!-- source: internal/le/interoplab/docker.go -- dockerRemoveTimeout, Docker.confirmRemoval -->

A `docker rm -f` the daemon refuses with "removal of container <name> is
already in progress" is not a failure either: the daemon is already removing
it, as `--rm` does for a one-shot whose bound ended. The wrapper inspects the
container at once, then every `createSettleInterval` until
`createSettleWindow` ends (`Docker.awaitRemoval`). Gone is "removed", an
inspect that fails is "unknown", and a container still present when the window
ends is reported by name as still present, with `./le test integration
cleanup`. Only a container removal gets that answer: it is the one "already in
progress" refusal in the dockerd 29.9 binary, so a network or image removal
keeps the single inspect above.
<!-- source: internal/le/interoplab/startsettle.go -- removalInProgressAnswer, Docker.awaitRemoval, pendingRemovalError -->
<!-- source: internal/le/interoplab/docker.go -- Docker.forceRemoveContainer -->

A one-shot container (`Docker.RunOneShot`: the kernel probe, a host
preflight, a terminal-demo render) runs in the foreground with `--rm` and a
`ze-oneshot-<random>` name. Killing the docker client stops nothing the
daemon runs, so when the caller's context is canceled or the one-shot's bound
ends, the wrapper removes the container by that name on a context the
cancellation does not reach, and reports the removal's outcome with the
run's error. Its free-form `OneShotContainer.Arguments`, like a lab peer's
`PeerConfig.Arguments`, are refused before docker runs when they carry
`--name` (which would replace the name the removal finds it by), a `ze.lab`
label in any spelling (which would override the owner labels), or
`--label-file`, with a `BUG:` error naming the field. Any spelling includes
`-l` at the end of a short-flag cluster such as `-dl <v>`, `-dl=<v>` or
`-dl<v>`, read the way docker's flag parser reads one: past the value-free
flags of `docker run` (`-d -i -P -q -t`), stopping at the first flag that takes
a value. `--name` has no short form.
<!-- source: internal/le/interoplab/docker.go -- Docker.RunOneShot, refuseOwnedArguments, labelFlagValue, clusterLabelValue -->

A caller outside a lab Suite that needs a long-running container, such as the
deployment proofs (`./le test deployment l2tp`, `vpp-iface`,
`vpp`), starts it with `Docker.RunDetached`. Its typed spec
(`DetachedContainer`: platform, network and address, capabilities, devices,
mounts, environment, working directory, entrypoint, command) carries no raw
docker flag, and the container carries the same owner labels, so a run killed
before its own removal is reaped like a lab's. Commands inside it run through
`Docker.ExecAttached`, with attached streams and their own bound. Those verbs
root on SIGINT and SIGTERM, remove their container on a context the signal
does not reach, and name a failed removal in the report's
`container-removal-error`, exiting 1. The removal is owed from the moment
its `docker create` was issued, under the same `ContainerMayExist` test a lab
uses: the daemon creates the container before it starts it, so a start it refuses
(a device the host lacks, such as `/dev/vhost-net`) or a Ctrl-C during the
start still removes the container. A run that returned an error (a step it
could not perform, or an interrupt) reached no verdict, so it prints none: the
error, then a removal that failed with the command that finishes it, and it
exits 1.
<!-- source: internal/le/interoplab/container.go -- Docker.RunDetached, Docker.ExecAttached -->
<!-- source: internal/le/test/deployment/deployment.go -- startProofContainer, removeContainer -->

Killing the docker client does not cancel a create the daemon already
accepted, so after a Ctrl-C during `docker create` the container can appear after
the first `docker rm -f` answered that no container has that name. Docker
29.9 gives that answer as exit 0 with no output, and prints the name only for a
container it removed; older releases refuse with "No such container", and both
answers count as absent. When a start failed or was canceled, `Docker.RemoveContainer` does not accept that
first answer. It runs `docker rm -f` again every `createSettleInterval` until
`createSettleWindow` ends, and removes the container if it appears. If the
container appears and cannot be removed, or the wait is stopped, the error
names the container and `./le test integration clean`. This applies to every
start that marks its name: `Docker.RunDetached` (the deployment proofs, the
benchmark), a lab peer's run, and a one-shot container. A create that lands
after the window still carries the owner labels, so the cleanup removes it.
Removing a container whose start succeeded takes one `docker rm -f`. So does
any later removal of a name: the first removal after a failed start uses the
mark up, whatever its `docker rm -f` answered.
<!-- source: internal/le/interoplab/startsettle.go -- createSettleWindow, Docker.removeSettlingContainer, Docker.markUnsettled -->
<!-- source: internal/le/interoplab/docker.go -- Docker.RemoveContainer, Docker.RunOneShot, Docker.runContainer -->
<!-- source: internal/le/test/deployment/actions.go -- notReached, proofNotReached -->

A docker command le stopped is named for what stopped it. One whose own bound
ended reads "did not finish within <bound>" and carries exit 124, as
`timeout(1)` answers. One that a deadline of its caller's context ended first
reads "was cut short by its caller's deadline after <elapsed>, before its own
<bound> bound": a `Wait` window that closed while its probe's exec ran is the
usual case, and the command did not hang. It carries exit 124 and still wraps
`context.DeadlineExceeded`, so a caller that branches on a deadline takes the
same branch; only the text differs. The runner tells the two apart by the
cause the command's own bound records, not by reading the caller's context
afterwards, which a deadline passing just after the bound fired would fool. A
lab cross-compile its caller cut short is refused the same way, without the
slow-build reasons. One whose context was canceled, by an interrupt reaching
the verb's signal root or by the run stopping, reads "was canceled before it
finished" and carries no exit code, because the code would be le's own kill.

Every docker command runs in a process group of its own, so a terminal Ctrl-C
reaches `le` and not the docker client: the signal root cancels the run, and
the removals it then issues on a context the cancel does not reach are not
killed by the same signal, or by a second Ctrl-C. A command handed a terminal
as one of its streams stays in the group of `le`, where reading the terminal
raises no SIGTTIN ("How a suite's child processes end" in
`runner-architecture.md`).
<!-- source: internal/le/interoplab/process.go -- systemProcessRunner.Run, callerDeadlineError, sharesTerminal -->
<!-- source: internal/le/interoplab/docker.go -- commandError.Error -->
<!-- source: internal/le/interoplab/zebuild.go -- stageBinary, buildCutShortMessage -->

The multi-DUT benchmark (`./le perf run`, `./le perf record evidence`) is the
other such caller. Its network goes through `Docker.CreateNetwork` and
`Docker.RemoveNetwork` with the owner labels, each DUT and the sender through
`Docker.RunDetached`, the readiness wait through `Docker.ContainerRunning`,
and each image through `Docker.Build` (a named build context, such as
FreeRtr's source checkout, is a typed `NamedBuildContext`) followed by
`Docker.ReleaseImage`, which drops the run-owned tag and keeps the DUT's own.
Only BuildKit accepts `--build-context`, so a build that carries a named
context first asks `docker buildx version`. When the docker CLI has no buildx
plugin, `docker build` would run the legacy builder and answer with its usage
text, so `Docker.Build` refuses before `docker build` runs: the error names
BuildKit and the missing plugin, and names `./le setup install` as the fix.
That run's `docker-buildx` step installs the plugin on macOS and names the
package to install as root on Linux (`docs/guide/developer-setup.md`, "Docker
labs"). The error then gives the same install by hand: `brew install
docker-buildx` and the `cliPluginsExtraDirs` entry Homebrew prints on macOS,
added to the config file this docker client reads (`$DOCKER_CONFIG/config.json`
from the client's environment, else `~/.docker/config.json`, resolved by
`setup.DockerConfigPath`, the helper the setup step edits it through), and the
distribution's buildx package on Linux. An environment that sets
`DOCKER_BUILDKIT` to a false value forces the legacy builder even with buildx
installed, so that build is refused too, naming the variable and
`unset DOCKER_BUILDKIT`; Ze never overrides the setting. The named context is
never dropped to make the build run.
<!-- source: internal/le/interoplab/buildkit.go -- Docker.requireBuildKit, legacyBuilderForced -->
<!-- source: internal/le/setup/buildx.go -- BuildKitSetupCommand, DockerConfigPath -->
`Docker.ContainerRunning` answers an inspect it cannot read as an error, never
as "not running". It removes only a DUT or sender name it recorded, and records
one only when `interoplab.ContainerMayExist` says its `RunDetached` may have
left a container: never for a name the daemon refused as another container's.
<!-- source: internal/test/perfrunner/run.go -- Runner.measure, Runner.buildImages, Runner.startContainer, Runner.removeContainer -->
<!-- source: internal/le/interoplab/container.go -- Docker.ContainerRunning -->

`Suite.Run` inspects resources after the Docker probe and before Preflight.
It prints each proposed removal or skip, then `interop: cleanup: N to remove,
N kept, N failed, N unknown`. An empty inspection prints `interop: cleanup:
no Ze lab resource on this Docker daemon`. A failed listing stops setup and
names the failing Docker command to diagnose before another run.
<!-- source: internal/le/interoplab/lab.go -- Suite.Run -->
<!-- source: internal/le/interoplab/orphans.go -- OrphanReport.Summary -->

Before a scenario creates resources, its pre-clean reclaims a same-name resource
only when all labels equal this process's labels (`ownerIdentity.created`).
This includes an earlier scenario's shared network whose removal outlasted its
bound. Every other owner causes a refusal, including an exited owner. The
refusal names the lab's suffix variable, such as `ZE_L2TP_INTEROP_SUFFIX`, when
available, or another action that avoids the conflicting name. The scenario's
teardown removes only resources the scenario itself created.
<!-- source: internal/le/interoplab/lab.go -- Suite.SuffixVariable, Lab.cleanup -->
<!-- source: internal/le/interoplab/orphans.go -- Docker.claimName, OrphanReport.Summary -->

`./le test integration clean` runs the cleanup by hand and exits 1 when a
removal failed, naming the failing command. `./le test integration clean
dry` lists what would go and what stays, removes nothing, and also lists
`ze-interop-retained:` tags left from before the labels existed, which no mode
removes. Both render through `| json`.
<!-- source: internal/le/test/integration/cleanup.go -- labCleanup -->

### The Docker probe

`Suite.Run` first asks the daemon `docker info`, and nothing else starts until
it answers. `./le test integration clean`, the VPP PPPoE proof and every
`labtest` server ask it the same way (`Docker.Probe`), and so does the kernel
check's read of the daemon's security options, which decides the probe
container's argv (`dockerAppArmor`). Several sessions share one daemon, and a
load spike can make one answer slow while the daemon is alive: one 15 s probe
failed an hour-long `./le feature run feature bgp-protocol` three times by
2026-11-30, and `docker info` answered in 0.85 s moments later.

Each attempt is bounded at 15 s (`dockerInfoTimeout`). An attempt that its own
bound ended is made again, up to 8 attempts, which is a 2-minute wait in all
(`dockerInfoWaitMax`), in line with the 2-minute `docker create` and `docker
start` bounds. A daemon that answers none fails with the command, the attempts
and the total wait, "`docker info` got no answer from the Docker daemon in 8
attempts of 15s each (2m0s in all)", and names `docker info` as the command to
run until it answers quickly. Every other answer ends the probe at its first
attempt, because a second would answer the same: a refused socket or a docker
error exits at once with a code and its stderr, a cancel stops the run, and a
caller's deadline that cut the attempt short has no time left to give. The
daemon's kernel release, which only adds context to a kernel-check refusal,
is read once.
<!-- source: internal/le/interoplab/docker_info.go -- Docker.Probe, Docker.dockerInfo, boundEndedCommand, dockerInfoUnanswered, dockerInfoWaitMax -->
<!-- source: internal/le/interoplab/kernelcheck.go -- dockerAppArmor, dockerKernelRelease -->

### The Docker host kernel check

A container runs on the Docker daemon's kernel, so a kernel feature a scenario
needs and that kernel lacks fails scenarios for a fact about the host.
`mobike-initiator` and `mobike-responder` showed the cost: on a 6.8 kernel they
spent fifteen minutes and reported two protocol failures that were the missing
`XFRM_MSG_MIGRATE_STATE`. Every Docker run that runs Ze therefore checks the
daemon's kernel first for the capabilities that suite and its selected scenarios
actually require, and refuses a kernel that lacks any required feature. The
owner's ruling is that a wrong kernel for a required feature "should not be
possible - fail": there is no skip, no warning mode and no exemption, while
unrelated kernel features (for example SRv6 patches during a pure-BGP run) do
not block suites that do not use them.

Full-host checks (`./le setup docker kernel check`,
`./le verify evidence release-candidate`, and any suite that leaves
`Suite.KernelCapabilities` unset) probe every enrolled capability. A suite that
declares `Suite.KernelCapabilities` (`KernelCapabilitiesNone` or
`KernelCapabilitiesRequired(...)`) unions its selectors with each selected
`ScenarioPlan.KernelCapabilities`: when the union is empty no kernel-capabilities
probe container runs, and when non-empty `Suite.Run` starts the staged ze
(`Suite.StagedZe`, from `StagedZePath`) in a throwaway container naming only
those selectors:

```bash
docker run --rm --cap-add NET_ADMIN --cap-add SYS_ADMIN --network none \
  -v <staged ze>:/ze:ro alpine:3.24.3 /ze doctor kernel-capabilities '|' json [subsystem <selector> ...]
```

`ze doctor kernel-capabilities` probes every capability a package enrolls in
`internal/component/kernelcap` when no `subsystem` selector is passed, or only
the exact/trailing-wildcard selectors requested (`kernelcap.ProbeSubsystems`),
refusing any selector that matches no enrolled capability
(`docs/architecture/doctor-and-health-checks.md`). `NET_ADMIN` lets the netlink API
probes ask, and `SYS_ADMIN` lets namespace probes unshare a network namespace.
`TUNDeviceArguments` (`--device /dev/net/tun`, from
`internal/le/interoplab/tundevice.go`) is added when probing all capabilities or
any `srv6*` selector so the SRv6 behavioral probe can open a TUN device inside
Docker. Without those grants a probe answers `unknown`, which also refuses.

<!-- source: internal/le/interoplab/kernelcheck.go -- kernelProbeContainer -->
<!-- source: internal/le/interoplab/tundevice.go -- TUNDeviceArguments -->

On a daemon whose `docker info` security options list `name=apparmor`, the
probe container runs under Ze's AppArmor profile instead of `docker-default`
(`--security-opt apparmor=ze-kernel-probe`): docker-default denies the namespace
probes' private `/proc/sys` mount and sysctl writes, and those rows would read
`denied` (owner D-7: the host is set up for Ze, never unconfined). On a Linux
client whose `/sys/kernel/security/apparmor/profiles` lacks the profile, the
check refuses before any container starts and names
`./le setup docker kernel apparmor confirm ze-kernel-probe`. An unreadable list
(apparmorfs refuses it to a reader without policy-view privilege, such as a
non-root user) is never read as "loaded": the probe runs, and
when runc answers "unable to apply apparmor profile" the check refuses with the
same command rather than reporting an unreadable answer. Both refusals also name
the daemon's kernel release and the kernel route below, because the profile lets
the probe answer and adds no kernel feature: a stock kernel may still lack some
(MOBIKE's xfrm migrate, for example), and the operator reads the whole path in
one run. On a Mac both refusals, and a `denied` row's fix, name the same
command and say that there it loads the profile into the Colima VM behind the
Docker endpoint, and that the labs' `ze` profile boots Ze's kernel, which
applies no AppArmor, so a daemon applying it is one DOCKER_HOST names
(`appArmorColimaLoad`); then the macOS route, `./le setup docker host start`.
Colima's Ubuntu `default` VM applies AppArmor and holds only the profiles loaded inside it, so
runc's "write ... attr/apparmor/exec: no such file or directory" is the
kernel's answer for a profile it has not loaded (colima 29.5.2,
`6.8.0-117-generic`, 2026-10-21: `docker-default` applies, an unknown name
fails with the same text). On a client
that is neither Linux nor macOS neither refusal names the load command, which
refuses there (`appArmorLoadPlatform`): the refusal says so, still names the
daemon's kernel release, and names only the kernel route. The client system is the one the `Docker` wrapper
records in its owner labels (`ze.lab.os`); it is read from the client even when
the machine or boot identity is not, so a host with no `/etc/machine-id` still
gets the Linux text (`readHostFacts`).
<!-- source: internal/le/interoplab/orphans.go -- readHostFacts -->

A security options query that fails or prints no JSON refuses, because the argv depends on
it. Ze's own kernel carries no AppArmor, so the QEMU guest's daemon lists none
and the guest route is unchanged.

<!-- source: internal/le/interoplab/kernelcheck.go -- dockerAppArmor, appArmorProfileMissing, appArmorProfileUnapplied, appArmorRefusal, deniedFix, kernelProbeContainer -->
<!-- source: internal/le/setup/docker/kernel/dockerkernel_apparmor.go -- appArmorLoadPlatform -->
<!-- source: internal/le/interoplab/apparmor.go -- appArmorColimaLoad -->

The probe is the first container to run under a Ze profile, and the same rule
holds for every lab container: one that needs more than docker-default grants
runs under a Ze profile that grants exactly that, never `apparmor=unconfined`.
Each profile registers in `interoplab` (`RegisterAppArmorProfile`, from a lab's
`register_apparmor.go`) with its name, what runs under it, what docker-default
denies it, its text and the command to run once it is loaded. A peer names its
profile in `PeerConfig.AppArmorProfile`. On a daemon that applies AppArmor the
container starts with `--security-opt apparmor=<name>`; on a Linux client whose
profile list lacks it, the lab refuses before the container starts, naming
`./le setup docker kernel apparmor confirm <name>`; where that list is
unreadable the container runs, and when runc answers "unable to apply apparmor
profile" the lab refuses naming the same command (`labAppArmorUnapplied`); on a
Mac both refusals name the command, which loads the profile into Colima's VM,
and then the macOS route, `./le setup docker host start`; on any other client they name the route
instead of the command, which refuses there (`appArmorLoadUnreachable`); on a
daemon that applies no AppArmor the option is left out. `ze-kernel-probe` parses with `apparmor_parser -Q`
4.0.1 (Ubuntu 24.04).
<!-- source: internal/le/interoplab/apparmor.go -- labAppArmorProfileMissing, labAppArmorUnapplied, labAppArmorRefusal, appArmorLoadUnreachable -->

A lab peer runs with no more than its daemon needs, never `--privileged`
(`plan/release/validation/spec-lab-containers-least-privilege.md`). A sysctl set once
before the daemon starts is a `--sysctl` argument, written by Docker into the
peer's own network namespace. A sysctl written while the peer runs takes
`interoplab.NetSysctlWriteArguments` (`systempaths=unconfined`) together with
the generic profile `ze-lab-net-sysctl`, which is docker-default with every
`/proc/sys` write denied outside `net/` and every mount denied; any lab names it,
none defines its own copy (owner, 2026-10-10: one shared profile granting only
what the labs together need). The VRRP scenarios' ze (any scenario carrying
`keepalived.conf`) is such a peer: once it knows its interface VRRP writes the
per-device knobs under `net/ipv4/conf/` and `net/ipv6/conf/` and the
namespace-wide `net/ipv4/conf/all/rp_filter` and
`net/ipv4/icmp_errors_use_inbound_ifaddr` (`applyDataplaneSysctls`,
`internal/plugins/vrrp/dataplane_linux.go`), and
`TestVRRPWritesOnlyLabGrantedSysctls` records every write it makes and checks
the profile grants each. The ze of a scenario whose `ze.conf` has a
network instance takes the same grant
(`zeWritesNetSysctls`, `internal/le/interoplab/bgp/prepare.go`): Ze holds
`raw_l3mdev_accept`, `tcp_l3mdev_accept` and `udp_l3mdev_accept` at 0 and refuses
to start when it cannot. In the IPsec lab the NAT box, strongSwan and ze hold
`NET_ADMIN`, and ze also holds `BPF`, because `vpn ipsec application-override
deny` (the default) loads and attaches its setsockopt guard and fails the apply
without it (`capabilityBPF`, `internal/le/interoplab/ipsec/ipsec.go`). In every
scenario ze also holds the host's `/dev/net/tun` (`interoplab.TUNDevice`,
`--device`) and runs under `ze-lab-net-sysctl` with `/proc/sys` writable: a
Child SA that receives UDP-encapsulated ESP makes ze create the `ze-espform`
TUN device and write its `disable_policy` and `rp_filter` (`openESPFormTUN`,
`internal/component/ike/dataplane/espform_tun_linux.go`), and the install is
refused when either fails. Whether an SA is encapsulated is decided at run
time (NAT detection, MOBIKE, which floats IKE to port 4500 before IKE_AUTH, or
a peer that came in on 4500), so no scenario is exempt. `TUNSETIFF` needs
`CAP_NET_ADMIN` in the container's namespace, which ze already holds. The NAT
box sets its three sysctls through `--sysctl`; strongSwan
runs under `ze-lab-net-sysctl` only in a scenario whose `scenarioCheckers`
entry sets `writesPeerSysctl` (`internal/le/interoplab/ipsec/checkers.go`),
because its checker writes strongSwan's sysctls at run time (it cuts the
reassembly marks through `dropFragmentsAtPeer`, or enables IPv6 on the lab
interface through `vtiIPv6PeerInner`), and `TestIPsecLabPeersRunWithoutPrivilege`
checks the profile grants every one of them;
`TestOnlyCheckersThatWritePeerSysctlsAreFlagged` reads the source and refuses
a checker that reaches one of those helpers without the flag, or the flag
without the write. In the L2TP lab ze and the xl2tpd LAC hold `NET_ADMIN` and
`--device /dev/ppp`, and the preflight probes with the same grants and loads no
module, so it passes only where the peers can run. The PPPoE lab grants ze,
accel-ppp and the pppd client the same two, its preflight probes the same way,
and no PPPoE image installs `kmod` or runs `modprobe`. The RADIUS subscriber lab
grants ze and its LAC the same two and FreeRADIUS neither.

The `/dev/ppp` half of those preflights is declared once, in
`internal/le/interoplab/pppdevice.go`, because the Docker host kernel check
below passes only `/dev/net/tun` and does not attach `/dev/ppp`. Each lab still runs one preflight
container: it puts `PPPDeviceProbe` (the line printing `DEV_PPP=ok` or
`DEV_PPP=missing`) first in its `sh -c` command and adds its own probes, parses
the output with `ParsePreflight`, takes the device entry of its refusal from
`PPPDeviceMissing`, and refuses a container that did not run through
`PPPPreflightRunRefusal`. That refusal always wraps Docker's error, keeping the
operation, exit code, stderr and cause, and adds `sudo modprobe ppp_generic`
only when Docker's stderr names `/dev/ppp`.

<!-- source: internal/le/interoplab/pppdevice.go -- PPPDeviceArguments, PPPDeviceProbe, ParsePreflight, PPPDeviceMissing, PPPPreflightRunRefusal -->

The TUN clone device is declared once too, as `TUNDevice` and
`TUNDeviceArguments` in `internal/le/interoplab/tundevice.go`. The kernel probe
container (`kernelProbeContainer`), the IPsec lab's ze, and the home-CPE lab's
CPE all take it from there. It has no
preflight: Ze's kernel builds `tun` in (`CONFIG_TUN=y`,
`deploy/kernel/runtime/runtime.config`), so a Docker host on Ze's kernel always has
the node, and on any other host Docker refuses the container start with an
`error gathering device information` line naming `/dev/net/tun`.
`TestIPsecLabPeersRunWithoutPrivilege` holds the IPsec lab's ze to exactly
`NET_ADMIN`, `BPF`, that device and the net sysctl grant.

<!-- source: internal/le/interoplab/tundevice.go -- TUNDevice, TUNDeviceArguments -->

<!-- source: internal/le/interoplab/apparmor.go -- RegisterAppArmorProfile, appArmorSecurityOption, labAppArmorProfileMissing, labAppArmorUnapplied -->
<!-- source: internal/le/interoplab/apparmor_netsysctl.go -- NetSysctlAppArmorProfileName, NetSysctlGranted -->
<!-- source: internal/plugins/vrrp/dataplane_linux.go -- applyDataplaneSysctls -->

The check runs after the preflight, because it needs the staged ze, and before
the first image build, so a refused host costs no build and counts no scenario.
It refuses when:

| Answer | Refusal names |
|--------|---------------|
| a row is `unknown` | the probe failure, every non-present row by subsystem, `CONFIG_` symbol, state and reason, and the daemon's kernel release. Unknown does not establish a missing kernel feature and never prescribes an install, kernel rebuild or reboot. Resolve the reported probe failure and rerun the same `/ze doctor kernel-capabilities '\|' json` probe through `./le setup docker kernel check ze '<staged-ze>'`, with the actual supplied executable shell-quoted in the refusal so the retry does not cross-build a different capability population |
| no row is `unknown` and a row is `absent` or `denied` | every such row by subsystem, `CONFIG_` symbol, state and reason, the daemon's kernel release, and the next step for the platform (`DockerKernelRoute`, owner D-6), its command on a line of its own: on Linux a kernel with every feature or `./le setup docker kernel install` and a reboot; on a daemon whose kernel release already ends in `-ze` (Ze's `CONFIG_LOCALVERSION`: the QEMU guest of `./le test qemu docker-lab`, or a host after the install), on any client system but macOS, Ze's runtime kernel's own fix instead (`dockerKernelRouteFor`: add the options to `deploy/kernel/runtime/runtime.config` and `runtime.require`, then rebuild the kernel cache entry with `./le build host-driver` and `./bin/ze-host appliance kernel --target runtime --arch <arch>`); on macOS the `ze` Colima profile, which boots Ze's docker-host image on Ze's runtime kernel: unset a DOCKER_HOST that names another daemon, or add the options to `deploy/kernel/runtime/runtime.config` and `runtime.require` and rebuild the image with `./le setup docker host build`, then `./le setup docker host start`; on any other system the refused run's own le words against the Docker daemon of the Ze-kernel QEMU guest, `./le test qemu docker-lab lab '<the words>'` printed with the words filled in, followed by `env '<NAME=value>'` with each scenario selector variable the suite declared to `ReadEnvironment` and the run set (`IPSEC_INTEROP_SCENARIO=mobike-responder`, for example), so the guest reruns the one scenario rather than the whole suite; or `./le test qemu docker-lab` (boot and check only) when the process is not le or a word or an assignment holds white space or a quote. A `denied` row adds, on a daemon applying AppArmor, `./le setup docker kernel apparmor confirm ze-kernel-probe`; on any other daemon it says the policy the row names must grant the probe its steps, and under SELinux names `sudo ausearch -m avc -ts recent` to read the denial |
| the container fails, or prints no JSON | the command it ran, its exit code, stdout and stderr |
| the answer holds no row | the command it ran |
| every row is `present` but the probe exits non-zero or answers `ready` false | the command it ran, its exit code and the `ready` it read: the producer's verdict and its rows disagree, so the answer is unread, never a pass |
| the suite names no staged ze | `Suite.StagedZe` |

The refusal is the suite's setup error: `interop: setup: <reason>`, exit 1. The
`docker-l2tp-ppp` and `docker-pppoe-accel` deployment proofs run the
L2TP and PPPoE suites, so they reach the same check. A suite with no kernel
module of its own, such as the FreeRADIUS admin-login suite, is checked too:
the owner's rule is about the host, not about the scenario.

The `vpp-iface` VLAN QoS scenario (`vlan-qos-reload`) runs in its own VPP and
two peer containers connected by moved veth pairs (`NET_ADMIN` only, attached to
VPP via `af_packet_plugin.so`) with a cross-compiled Linux AF_PACKET raw-socket
probe (`TestVPPIfaceWireProbe`). It first verifies a directly created control
VLAN pair (`v101`/`v201` with `ingress-qos-map 5 -> 5` and `egress-qos-map 5 ->
3`) rewrites an injected IPv4 802.1Q frame (`VID=101, PCP=5`) to raw captured
wire bytes `VID=201, PCP=3` (`decodeVLAN8021Q`, decoding TPID `0x8100` and
`PCP = TCI >> 13` directly rather than parsing `tcpdump` text). It then reloads
to create `in.100` and `out.200` without QoS maps (clearing the control maps so
VPP's egress map pool starts empty), confirms baseline wire forwarding leaves
`PCP=0`, reloads to attach `ingress-qos-map 5 -> 5` on `in.100` and
`egress-qos-map 5 -> 3` on `out.200` on unchanged sub-interface indexes, and
asserts both VPP's record/mark/egress-map state and raw wire capture
(`VID=200, PCP=3` matching the control pair). A final reload removes both maps
and proves VPP reports no record, mark or egress map on `in.100`/`out.200` and
an injected `VID=100, PCP=5` frame leaves with `VID=200, PCP=0`.
<!-- source: internal/le/test/deployment/vppifaceqos.go -- standaloneLab.proveVLANQoSReload, buildVLANQoSFrame, decodeVLAN8021Q, qosVLANRow -->
<!-- source: internal/le/test/deployment/vppifacestandalone.go -- standaloneLab.plan, standaloneLab.captureAndSendWireFrame -->

The `vpp-iface` deletion scenario (`interface-delete`) keeps one Ze daemon
running in the shared VPP container through three reloads. It starts with dummy
`gone0` carrying `10.97.1.1/24`, strict IPv4 uRPF, MPLS input, and two VLANs
(`v200` and `v201`, each with its own LCP pair). The first reload removes `v200`
alone: `gone0` must keep its exact VPP index and `10.97.1.1/24` (verified via
`show interface addr`), sibling `v201` must keep its exact VPP index and LCP
pair, and `v200` plus its LCP pair must be absent. The second reload removes
`gone0` while `v201` is still configured (`pruneOrder`), and `gone0`, `v201`,
and both their LCP pairs and TAPs must be absent from `show interface` and
`show lcp`. The third reload adds `added0`, which must take the index `gone0`
released, accept labeled frames, and check source addresses. After every step,
`kept0` (untouched by the reloads) must still accept labeled frames on its
interface and on its TAP. The scenario reads `show interface features` (because
`show mpls interface`'s enable count outlives a deleted interface), and fails
explicitly if VPP hands `added0` any other index.
<!-- source: internal/le/test/deployment/vppifacedelete.go -- vppIface.proveInterfaceDelete, deleteProof.keptUnchanged, deleteProof.indexReused, vppInterfaceAddrs -->

The `vpp-iface` MPLS TAP-reuse scenario (`mpls-tap-reuse`) runs in its own VPP
and two peer containers connected by moved veth pairs (`NET_ADMIN` only,
`af_packet_plugin.so`, `linux_cp_plugin.so`, and `linux_nl_plugin.so`). It
starts with `keep0` (AF_PACKET + LCP TAP + `mpls { enabled true }`) and `gone0`
(dummy + LCP TAP + `mpls { enabled true }`), recording `gone0.tap`'s
`sw_if_index` (`oldGoneTapIndex`). It injects raw `0x8847` frames from Linux
through `keep0`'s LCP TAP and captures them on `keep0`'s peer veth before and
after two commits that modify and delete `gone0` while leaving `keep0` untouched
(proving `ReplaceMPLSInput` leaves LCP host TAPs alone). After `gone0` is
deleted, it creates `host-veth-new` accounting for VPP's LIFO free-index pool,
strictly asserts `new.sw_if_index == oldGoneTapIndex` (`verifyReusedTAPIndex`),
enables MPLS on `new0` via Ze, injects a raw `0x8847` frame on `new0`'s peer
veth, and captures the label-swapped `0x8847` frame on `keep0`'s peer veth.
<!-- source: internal/le/test/deployment/vppifacempls.go -- standaloneLab.proveMPLSTAPReuse, buildMPLSFrame, decodeMPLSFrame, verifyReusedTAPIndex -->

The `vpp-iface` RSVP-TE transit swap scenario (`rsvpte-transit-swap`) runs in
its own VPP and two peer containers (`peerA` and `peerB`) connected by moved
veth pairs (`NET_ADMIN` only, `af_packet_plugin.so`, `linux_cp_plugin.so`, and
`linux_nl_plugin.so`), with VPP v26.06 patch `0113` redirecting outbound IPv4
`ip4-punt` frames (including RSVP Router Alert IP options) from LCP host TAPs
to their paired physical interfaces and `up0` (`10.91.1.1/24`) and `dn0`
(`10.91.2.1/24`) configured with `mpls { enabled true }` on `backend vpp` and
`rsvp-te { router-id 10.91.1.1; refresh-period 2; interface up0/dn0 }`. `peerA`
sends a raw IPv4 protocol-46 Router Alert `PATH` frame (`buildRSVPPathFrame`)
toward `10.91.9.1/32` with strict ERO (`10.91.1.1 -> 10.91.2.2 -> 10.91.9.1`),
Ze relays `PATH` out `dn0`'s LCP TAP (`RSVP_HOP=10.91.2.1`) to `peerB`, and
`peerB` replies with a raw `RESV` frame (`buildRSVPResvFrame`) advertising
label `5000`. Ze allocates transit label `L_in`, installs `L_in:eos` and
`L_in:neos` swapping to `5000` via `10.91.2.2` in VPP MPLS table 0
(`vppMPLSFIBHasSwap`) and `ze show mpls forwarding`, and sends upstream `RESV`
carrying `L_in` to `peerA`. The scenario then injects raw `0x8847` frames from
`peerA` and decodes captures on `peerB` (`decodeMPLSStack`), asserting EOS=1
uniform-mode TTL decrement (`[L_in, TTL=64]` -> `[5000, TTL=63]`), EOS=0
two-label outer swap (`[L_in(64), 9000(32)]` -> `[5000(63), 9000(32)]`), and
dropping of an unprogrammed label (`L_in+1`). Finally `peerA` sends a matching
Router Alert `PathTear` (`buildRSVPPathTearFrame`), `peerB` captures the relayed
tear, both VPP MPLS table 0 and `ze show mpls forwarding` withdraw `L_in`, and
a follow-up `L_in` `0x8847` frame is dropped.
<!-- source: internal/le/test/deployment/vppifacersvpte.go -- standaloneLab.proveRSVPTESwap -->
<!-- source: internal/le/test/deployment/vppifacersvpte_wire.go -- buildRSVPPathFrame, buildRSVPResvFrame, buildRSVPPathTearFrame, decodeMPLSStack, vppMPLSFIBHasSwap -->
<!-- source: third_party/vpp-patches-v26.06/0113-linux-cp-redirect-host-tap-ip4-punt-to-phy.patch -- lcp_itf_pair_add, lcp_itf_pair_del -->

The `ze-restart` scenario stops Ze while VPP keeps running. The first Ze makes a
dummy, a VLAN on it, a GRE, two IPIP and two VXLAN tunnels, and a WireGuard
interface. A second Ze starts on the same configuration, then a reload removes
the GRE tunnel, one IPIP tunnel, one VXLAN tunnel and the WireGuard interface.
VPP must then hold each of the four others once, under the index it had before
the restart, and none of the four removed ones. The scenario reads the tag of
each interface (`show interface tag`), where Ze writes the name its
configuration gives.
<!-- source: internal/le/test/deployment/vppifacerestart.go -- proveZeRestart, scenarioInterfaces -->

Eleven more `vpp-iface` scenarios run after those, each with a VPP of its own.
They give VPP a neighbor: a container with FRR, and a third container that sends
traffic through VPP. VPP makes each cable as a TAP, and a short-lived container
moves the Linux end of the TAP into the container at the other end. That needs
`NET_ADMIN` and no root on the host.
<!-- source: internal/le/test/deployment/vppifacebgplab.go -- plan, connect, moveCable -->

| Scenario | What VPP, Linux, FRR and Ze must show |
|----------|---------------------------------------|
| `bgp-route-wins` | Which route VPP uses when Linux and Ze both have one: a route Linux learned, a route typed by hand with a next hop, a `blackhole`, `unreachable` and `prohibit` route, and SRv6 steering. `vppctl` gives the steering, so the scenario proves the order and not that Ze steers. A Linux route that hides none of Ze's is not reported. At the end the scenario records how traffic fares while `show doctor` has VPP list 300000 more routes; that figure decides nothing |
| `bgp-session` | BGP over a port and a VLAN, in both families, opened by either side, with the learned routes in VPP. It also works after a commit that adds the VLAN and its peers, after a restart of Ze and after a restart of VPP |
| `bgp-port-without-pair` | A port that gets no Linux side still forwards, and Ze names the cause: a name Linux has, a name that is too long, a namespace that does not exist, a pair VPP refuses, a VPP without the plugin |
| `bgp-pair-late` | The Linux side holds an address VPP had before the pair |
| `bgp-bond-move` | A port gives up its Linux side when it joins a bond, is disabled or leaves the configuration |
| `bgp-vpp-elsewhere` | Ze and VPP in two network namespaces, then in one |
| `bgp-setting-refused` | With `/proc/sys` read-only, a port has no Linux side and still forwards, a dummy keeps its own, and Ze names the refusal. The same holds with the Linux devices in a named namespace |
| `bgp-named-netns` | A port gets its Linux side in a named namespace on the first commit after that namespace exists, and learns nothing from router advertisements there |
| `bgp-over-tunnel` | BGP over GRE, IPIP, VXLAN and WireGuard, with a TTL of 1. VPP forwards to the WireGuard peer by the routes Ze keeps, for each form of `allowed-ips`, through commits and a restart of Ze, and with `lcp { enabled false; }` |
| `bgp-far-neighbor` | Ze reports a neighbor that VPP has a route to and Linux has not, and the session comes up with `fib vpp` and `fib kernel` both set |
| `bgp-srv6-change` | Ze configures `routing { segment { srv6 { locator local { prefix 2001:db8:96::/64; } } } }`. No packet is lost while Ze changes a prefix from IP to SRv6 and back, SRv6 is used after a Ze that was killed left the IP route in VPP, and every SRv6 phase checks VPP's live `show sr policies` and `show sr steering-policies` output so every policy and steering BSID satisfies `locatorPrefix.Contains(bsid)`, `bsid != locatorPrefix.Addr()`, and `bsid != sid`. A second Ze, in the container that sends the traffic, sends both routes, so FRR's own SRv6 encoding is not part of the proof |
| `vpp-slaac-tap` | With `accept_ra=2`, `autoconf=1`, and `disable_ipv6=0` verified before and after on both parent `port0` and VLAN `port0.100`, FRR transmits IPv6 Router Advertisements and VPP counts them on both `tap2` and `tap2.100` while Linux `Icmp6InRouterAdvertisements` stays 0 and neither LCP tap learns a SLAAC address. In Phase B inside the same `l.ze` container, direct kernel control devices `ctl1` and `ctl1.100` learn global SLAAC addresses from the same FRR sender |
<!-- source: internal/le/test/deployment/vppifacebgp.go -- bgpScenarios -->
<!-- source: internal/le/test/deployment/vppifacebgpnetns.go -- proveSettingRefused, proveNamedNetns -->
<!-- source: internal/le/test/deployment/vppifacebgptunnel.go -- proveOverTunnel, proveFarNeighbor -->
<!-- source: internal/le/test/deployment/vppifacebgpsrv6.go -- proveSRv6Change, checkVPPSRv6CLIState, measureTable -->
<!-- source: internal/le/test/deployment/vpp_srv6_cli_test.go -- TestCheckVPPSRv6CLIState -->
<!-- source: internal/le/test/deployment/vppifacebgpproofs.go -- proveRouteWins, proveSession, provePortWithoutPair, provePairLate, proveBondMove, proveVPPElsewhere -->
<!-- source: internal/le/test/deployment/vppifacebgpslaac.go -- proveSLAACTap -->

The `vpp-slaac-tap` scenario runs in the same lab to verify IPv6 Router
Advertisement delivery on parent and VLAN LCP taps beside a same-container
kernel control.
<!-- source: internal/le/test/deployment/vppifacebgpslaac.go -- proveSLAACTap -->

The run stops at the first scenario that fails. To run only some, name them,
separated by commas. The names of the shared table work too, and an unknown name
is refused:

```
ZE_VPP_IFACE_SCENARIO=bgp-session,bgp-bond-move ./le test deployment vpp-iface
```
<!-- source: internal/le/test/deployment/vppifacebgp.go -- VPPIfaceScenarioKey, selectVPPIfaceScenarios -->

Ze writes kernel settings of the Linux devices VPP makes, so the container that
runs Ze has `/proc/sys/net` writable. A Docker host with AppArmor needs the
`ze-lab-net-sysctl` profile for these scenarios. Without it they do not start.
`bgp-setting-refused` is the exception: it keeps Docker's read-only `/proc/sys`
and does not use the profile. `bgp-over-tunnel` also needs WireGuard, GRE, IPIP
and VXLAN in the kernel of the Docker host, and `bgp-srv6-change` needs
`ip6_tunnel`.
<!-- source: internal/le/test/deployment/vppifacebgplab.go -- router -->

The `l2tp` and `vpp` deployment proofs run no suite. Nor does `vpp-iface`,
except for its three standalone veth/AF_PACKET scenarios (`vlan-qos-reload`,
`mpls-tap-reuse`, and `rsvpte-transit-swap`) and its eleven BGP scenarios, which run one suite each after
its daemon is built and checked. Neither does `TestVPPSRv6ServiceRoute` (build tag `integration`), which
prepares its daemon through the step `vpp-iface` uses. Each cross-compiles its own daemon to `tmp/evidence/bin/ze-linux-<arch>`, and
`buildCheckedDaemon` runs the same check with that binary right after the build,
before the proof inspects or pulls its peer image and before its first
container, so a refused host downloads and starts nothing. With
`NO_BUILD=1` the proof skips the build and probes with the daemon already at
that path, and refuses by name when there is none.

The terminal-demo render (`le site terminal-demo render` and `render all`) and
the renderer's `validate` mode run Ze in validator and recorder containers, so
both make the same check, through one shared preflight, with the demo binary
(`tmp/terminal-demos/bin/ze`) after confirming that binary exists and before the
renderer image is inspected or any container starts. A render whose selected
demos all declare the platform `portable` in `demos/terminal/manifest.json`
requires no kernel capability and skips the probe. Any other platform word keeps
the full check, and so does a run that holds one demo that is not portable.
<!-- source: internal/le/site/terminaldemo/render.go -- Engine.preflightContainers, needsKernelCheck -->

`./le perf run` and `./le perf record evidence` prepare the ze DUT's inputs
through the BGP lab's own staging whenever the selected build or test includes
Ze (every DUT, or `ze` named). That staging cross-compiles the same three
binaries `test/interop/Dockerfile.ze` consumes: `ze-linux`, `le-linux` and
`ze-le-linux`. A test then makes the same kernel check with the staged
`bin/interop/ze-linux` before the benchmark starts. A build-only invocation
stages before image construction, but starts no Ze and does not probe the
runtime kernel. Selecting only other DUTs neither stages Ze nor probes for it.

Every route refuses a staged ze path that holds no file, or holds a directory,
naming the path, before any docker command runs. Docker answers a bind mount of
a missing path by creating a root-owned directory there, which a later staging
then cannot replace. A missing file names, on a line of its own, the run's own
le words again: `env -u NO_BUILD ./le <words>` when the run skipped its build,
`./le <words>` otherwise (perf stages without `NO_BUILD`).
<!-- source: internal/le/perf/bench.go -- Bench.Run, runsZe, stageZe, stagedZe -->
<!-- source: internal/le/interoplab/kernelcheck.go -- checkDockerKernel, stagedZeMissing, stageZeAgain -->

`./le verify evidence release-candidate` runs the whole verify gate, Ze's
functional tests included, inside a container on the daemon's kernel. After the
clean-tree check and before the container starts, it cross-compiles a linux ze
for the daemon's architecture into `tmp/verify-evidence/ze-linux`, which git
ignores so the tree stays clean, and makes the same check with it. The
container never runs `--privileged`: it holds one `--cap-add` for each
capability the `option=needs-linux:caps=` vocabulary names and one `--device`
for each node a production path reached by a test opens (`/dev/ppp`, opened by
`ppp.DevPPPSetup`, and `/dev/net/tun`, opened by `openESPFormTUN` for an IPsec
Child SA that receives UDP-encapsulated ESP), read from the runner's own tables
(`runner.ContainerCapsDockerNames`, `runner.ContainerDevicePaths`), and keeps
Docker's default seccomp and AppArmor profiles. A test declares no device:
`TestContainerDevicesCoverWhatTestedPathsOpen` reads the L2TP and IPsec
dataplane sources for every `/dev` node they open, as a literal or a package
constant, and checks the table holds exactly those. A token added
to either table reaches the container with no other edit. `sys-time` is left out:
a container shares the Docker host's clock, so a verify run must not set it,
and the NTP restore test skips there through its own caps gate. A container
never loads a kernel module, so a Docker host without one of those nodes makes
Docker refuse the start; the run then answers an error naming the node and the
host command that creates it (`sudo modprobe ppp_generic` for `/dev/ppp`,
`sudo modprobe tun` for `/dev/net/tun`)
rather than a bare exit code.

The run is a release check only Thomas starts. The verb declares
`leaction.Action.WholeTree`, so before its body runs, and so before the
clean-tree check, the kernel probe or any docker command, the dispatcher
refuses it with exit 2 unless stdin and stdout are both terminals
(`human.RequireTerminal`). An agent's tool call reaches le through pipes, so it
is refused, and the refusal gives the exact line to hand Thomas and
`./le verify changed` for the agent's own evidence. The container is started
with `docker run -t`, which gives the inner `./le verify current`, itself a
whole-tree verb, a pseudo-terminal on stdin and stdout: the host side already
proved a person started the run, and the terminal carries that fact in without
an override keyword another caller could type.
<!-- source: internal/le/le/action/leaction.go -- Area.admit, Action.WholeTree -->
<!-- source: internal/le/verify/evidence/evidence.go -- Runner.container, ContainerScript -->

The container is a `Docker.RunOneShot`, so it carries the owner labels and a
name, and runs under a four-hour bound (owner D-1, 2026-10-19): the gate takes
25 to 53 minutes, so the bound never ends a normal run and only stops a wedged
daemon. SIGINT and SIGTERM cancel the action's root context; the wrapper then
removes the container by name, and the run answers the interruption as an
error, never as a failed gate. The three named cache volumes
(`ze-gomod-cache`, `ze-gobuild-cache`, `ze-apt-cache`) are mounted, never
removed: they are what keeps a second run minutes long.
<!-- source: internal/le/verify/evidence/evidence.go -- Runner.Run, Runner.container, evidenceContainerTimeout, deviceRefusal, dockerKernel, kernelZeRel -->
<!-- source: internal/le/verify/evidence/actions.go -- signalRooted -->
<!-- source: internal/test/runner/caps.go -- capsRequired, capDockerName, capsAltersHost, ContainerCapsDockerNames -->
<!-- source: internal/test/runner/devices.go -- containerDevices, ContainerDevicePaths, DeviceHostModule -->

On macOS the daemon in hand is the `ze` Colima profile's, which boots Ze's
docker-host image (`ai/META-DECISIONS.md`). With DOCKER_HOST unset or empty, every
docker command le runs for a lab, the kernel check included, carries
`DOCKER_HOST=unix://<colima home>/ze/docker.sock`, where the Colima home is
resolved as Colima resolves it (`$HOME/.colima` by default, `COLIMA_HOME` or
`$XDG_CONFIG_HOME/colima` when set; `dockerhost.ColimaHome`) (`dockerhost.Environment`,
through `Docker.run`, the one route to the process runner), whatever
`/var/run/docker.sock` or the current Docker context names. When that socket is
absent the first docker command refuses, before any image build or container,
naming the missing socket, that the labs on macOS run on the `ze` profile, and
`./le setup docker host start` on a line of its own; Colima's `default` profile
and the context are never used in its place. A DOCKER_HOST the operator set is
kept as it is, because it names a daemon on purpose (the QEMU docker-lab's
forwarded socket is one), and the kernel check stays the gate that judges that
daemon's kernel. `ze appliance build`, which every QEMU verb that builds an
appliance runs (`./le test qemu installer` and its siblings,
`vpp-hugepages`, `mpls-boot`, `appliance-hostname`, the two `crash-capture-*` verbs), runs
under the same selection. ffmpeg, which `le site terminal-demo` runs, is no Docker
client and runs under le's own environment.
<!-- source: internal/le/dockerhost/dockerhost.go -- Environment, Inherited, ZeSocket, DockerHostStart -->
<!-- source: internal/le/interoplab/docker.go -- NewDocker, Docker.run -->
<!-- source: internal/le/test/qemu/hugepages.go -- Hugepages.applianceEnv -->

`./le setup docker kernel check` asks the daemon in hand the same question. With
no `ze` it cross-builds `tmp/qemu/linux-<arch>/ze` for the daemon's architecture
(`docker version`'s server arch) through `BuildLinuxZe`, the producer
`./le test qemu docker-lab` uses; `ze <path>` names another. Either way the file
must be an ELF executable for that architecture, or the check refuses before any
container runs, naming the path, what it is instead (a directory, not ELF,
another machine), and the build route. `./le setup docker kernel apparmor` runs on
Linux, against this machine's kernel, and on macOS, against the Colima VM behind
the client's Docker endpoint (`docker context inspect`, `dockerhost.ColimaProfile`):
a `docker.sock` beside a `colima.yaml` names that directory's profile, under
any Colima home (`~/.colima`, `$XDG_CONFIG_HOME/colima` or `COLIMA_HOME`), and
the `docker.sock` at a home's root, which Colima forwards for the default
profile (its Lima instance `_lima/colima`), names `default`. It refuses any
other macOS endpoint, such as Docker Desktop's, naming the macOS route,
`./le setup docker host start`. On macOS
every step runs inside the VM through `colima ssh --profile <profile> --`: a VM
that does not answer `true` refuses naming `colima start --profile <profile>`, a
missing `colima` or `docker` names its `brew install`, and a question that
hangs for 30 s names `colima status --profile <profile>`. The profile is staged
under the checkout's `tmp/`, which Colima's home mount shows the VM at the same
path; a VM that cannot read it refuses before any root step, naming `colima
start --profile <profile> --edit`. It refuses where
`/sys/module/apparmor/parameters/enabled` does not read `Y` or
`apparmor_parser` is absent on that machine, installs the registered profile named after
`confirm` as `/etc/apparmor.d/<name>` (so it loads again at boot) and loads it
with `apparmor_parser -r -W`; without `confirm` naming a registered profile it
prints the two `sudo` steps of every registered profile, runs none, and names
the command that loads each. `./le setup docker kernel install` is the Linux
route: it installs the cached runtime kernel for the host's architecture under
`/boot` and `/lib/modules`, rebuilds the initramfs and the GRUB menu with the
Debian tools, and saves the new entry as GRUB's default by its title. It
refuses before any step unless `GRUB_DEFAULT=saved`, and unless the cached
release is the release the version `internal/appliance/kernel.version` pins
builds (`7.4.0` for pin `7.4`; see `docs/architecture/appliance/kernel-profiles.md`)
followed by the `CONFIG_LOCALVERSION` suffix its config declares (`-ze`, so never a bare
upstream release another kernel could own, nor an entry built before a version
bump), and unless the
cached kernel's config builds in, or as a module, every option this host
relies on its running kernel for: the PCI hotplug drivers when an interface in
`/sys/class/net`, or one netplan's generated
`/run/systemd/network/10-netplan-<id>.network` names, is a slot name (`ens18`,
which the kernel without them renames `enp0s18`); the option behind each
iptables table, match or target module in `/proc/modules`; and UFW's stock
matches and targets when `/etc/ufw/ufw.conf` exists. One table maps each
module to its option, and a loaded netfilter module it does not map is
refused by name. The refusal names each dependency, what the kernel would
break, the missing options, and the rebuild (`hostdeps.go`). After the steps
it reads `/boot/grub/grub.cfg`, through `sudo cat` when the host keeps it
root-only, to find the entry's title. Without
`confirm <release>` it prints the steps and runs none, because passwordless
sudo asks nothing: `./le setup docker kernel install confirm <release>`, where
`<release>` is the version `internal/appliance/kernel.version` pins with the
`-ze` suffix. The cache entry is keyed by the backend that built the kernel, and ze-host answers
docker's entry whenever the docker binary is on PATH, so a kernel built with
QEMU on such a host is named with `builder qemu`
(`./le setup docker kernel install builder qemu confirm <release>`); the dry
run's confirming command and every rebuild it prints keep that backend. A
reinstall replaces: it removes `/lib/modules/<release>` and
`/boot/initrd.img-<release>` before writing them again, so `cp -a` never nests
the new modules inside the old tree. The copy drops the cache's ownership, so
the installed modules belong to root, not to the user who built them. It prints each `sudo` step before it runs
it, and never reboots. Off Linux it refuses: on macOS it names the `ze` Colima
profile, `./le setup docker host start`; on any other system the guest route,
`./le test qemu docker-lab` (`docs/architecture/testing/qemu-integration.md`).
An interrupted or failed confirmed plan lists its completed command prefix and
unfinished work, including the GRUB default selection. A stop before its first
step says no install step started. A command that might have changed files
instead leaves an explicit do-not-reboot warning until installation finishes,
including the gap between removing and replacing modules. The refusal states
that no automatic reboot was requested and prints the exact command to finish,
with the same builder and confirmed release.
<!-- source: internal/le/setup/docker/kernel/dockerkernel.go -- runKernelInstallPlan, installPlanFailure, installStopped -->
<!-- source: internal/le/setup/docker/kernel/dockerkernel.go -- runDockerKernelCheck, dockerKernelProbeZe, linuxExecutableFor, runDockerKernelInstall, cachedKernelServesHost, readGrubConfig -->
<!-- source: internal/le/setup/docker/kernel/dockerkernel_apparmor_colima.go -- appArmorDarwinHost, appArmorStagedVisible, vmCommandMissing, vmCommandHung -->
<!-- source: internal/le/dockerhost/dockerhost.go -- ColimaProfile, ColimaSSH -->
<!-- source: internal/le/setup/docker/kernel/hostdeps.go -- netfilterModuleOptions, ufwModules, slotNameOptions, readHostFacts, hostDependencies, zeKernelServesHost -->
<!-- source: internal/le/test/qemu/dockerlab.go -- BuildLinuxZe, GuestZeRel -->
<!-- source: internal/le/interoplab/kernelcheck.go -- DockerKernelRoute, dockerKernelRouteFor -->
<!-- source: internal/core/kernelrelease/kernelrelease.go -- Suffix, IsZe -->

To ask a host by hand, stage ze with any lab once and run the command above.
`TestDockerKernelCheckOnThisHost` (build tag `integration`) does that against
the daemon this machine uses: it stages ze, starts the probe container and
nothing else, and judges the verdict against the rows it read. On colima's
`6.8.0-117-generic` (2026-10-10) the check refuses `ipsec-mobike`, `l2tp`,
`l2tp-ppp` and `mpls` as absent and `mpls-transit-mtu` as unknown, and an
unconfined probe on 2026-10-21 answered the same five rows: that kernel's
config leaves `CONFIG_XFRM_MIGRATE` unset, and its L2TP and MPLS routing
modules are in `linux-modules-extra`, which Colima's image does not install. Loading
Ze's profile there lets the probe answer; it does not make the check pass.

```bash
./le job run label kernel-host command go test -tags integration -count=1 \
  -run '^TestDockerKernelCheckOnThisHost$' ./internal/le/interoplab/
```
<!-- source: internal/le/interoplab/kernelcheck.go -- DockerKernel, checkDockerKernel, StagedZePath -->
<!-- source: internal/le/interoplab/lab.go -- Suite.Run, Suite.StagedZe -->
<!-- source: internal/le/test/deployment/daemonkernel.go -- buildCheckedDaemon -->
<!-- source: internal/le/test/deployment/vppiface.go -- vppIface.prepareDaemon -->
<!-- source: internal/le/site/terminaldemo/render.go -- Engine.preflightContainers, Engine.validationCheckAll, Engine.validateAndRender, Engine.checkKernel -->

The report prints only after the last scenario, so `Suite.Run` also writes
progress lines while it runs: one as image preparation starts, one when the
images are ready with the time it took, and two for each scenario, `interop: [i/n] name:
running` and then `pass` or `FAIL` with its elapsed time and error. They go to
`Suite.Progress`, or to stderr when that is nil, which is the job log in CI. A
suite that hangs then names the scenario that holds it. A failed progress write
does not fail the suite.
<!-- source: internal/le/interoplab/lab.go -- Suite.Run, Suite.progress, scenarioLine -->

A failure names the phase it happened in, after the elapsed time:
`interop: [i/n] name: FAIL (12s) in setup: <error>`. The phase is `setup`
(pre-clean, network, prepare, validation, images, start wrapping, a container
run), `readiness` (a peer's declared readiness wait) or `checker`. Only a
`checker` failure says anything about the feature: a helper that cannot start
fails every scenario in setup or readiness. The scenario's result carries the
same word in its `phase` field, which a pass omits, and the terminal report
prints `name: FAIL in <phase>: <error>`. A pass line is unchanged, and the
`: FAIL (` marker and a checker's `scenario <name> assertion N:` text are both
where the RFC recorder reads them. `runScenario` sets the phase as the run
advances and copies it onto a failed result, so no error text is matched.

When three scenarios in a row fail in setup or readiness, the suite stops. A
pass or a checker failure resets the count, so a run of feature reds always
runs to the end. The report lists every scenario after the stop under
`not-run`, counted neither passed nor failed, and `stopped` says why, with the
fix: correct the setup cause the failures name, then run the lab again with the
`./le` action its catalog registers (`Catalog.Action`). The summary line reads
`interop: 0 passed, 5 failed, 2 not run: <failed names>`.
<!-- source: internal/le/interoplab/phase.go -- ScenarioPhase, setupFailuresBeforeStop, Suite.stopReason, Suite.rerunCommand -->
<!-- source: internal/le/interoplab/lab.go -- Suite.Run, Suite.runScenario, SuiteReport.Text, ScenarioResult -->

Each local image build also creates a unique, run-owned tag. This keeps its
image ID available when another build replaces the shared cache tag.
The suite removes its tags after the scenarios, including after setup failure.
Image cleanup errors appear in `cleanup-errors` and make the suite fail.
<!-- source: internal/le/interoplab/docker.go -- Docker.Build, Docker.ReleaseImage -->

Scenario cleanup errors also make the suite exit unsuccessfully. They appear in
progress, terminal reports, and the scenario's `cleanup-errors` field. Cleanup
does not change the checker verdict, passed/failed counts, or failed scenario names.
<!-- source: internal/le/interoplab/lab.go -- Suite.Run, SuiteReport.Text, ScenarioResult -->

A failed scenario reads every container it started before the teardown
removes them, and its result carries one block per container in
`diagnostics`, which the terminal report prints under the verdict: the
state `docker inspect` reports (status, exit code, OOM kill, runtime
error), its container log, and, while the container still runs,
`ip -d -o link show` and `ip -br address show` from its namespace. A
daemon that logs to a file rather than its stdout (accel-ppp's `[log]
log-file`, xl2tpd's redirected stderr, a pppd `logfile`) leaves the
container log empty, so the scenario that configures the file declares it
on its peer (`PeerConfig.LogFiles`, a topology node's `logFiles`), and the
block then carries `tail -n 40` of each declared file. A checker's verdict names what it waited for; the blocks name why it never
came, such as a daemon that exited at start or a link device that is
missing. A read that fails is printed in place of its answer, and a read
whose program the image lacks (`docker exec` exit 127, as `ip` in the pulled
FreeRADIUS image) is printed as one `not read: the image carries no <program>`
line. The container
log is read whole (`docker logs --tail all`) and printed whole when it holds
at most 80 lines; a longer one is printed as its first 40 lines, the error
lines among the lines cut (a Ze `level=ERROR` record, the `error:` line ze
prints before it exits, a Go `panic:`; at most 20, with their count), and its
last 40 lines. A daemon that exits at startup prints its cause near the top
and a cascade of follow-on failures after it, so a tail alone can hide the
cause.
<!-- source: internal/le/interoplab/diagnose.go -- diagnosePeers, diagnosePeer, writePeerLog, isErrorLogLine, logFileProbe, Docker.ContainerState -->
<!-- source: internal/le/interoplab/docker.go -- Docker.LogsWhole -->

One `./le test integration <action>` invocation returns that action's full report.
Multiple action names return a combined summary.

The image-retention regression, `TestDockerBuildRetainsImageAcrossRetag`,
carries the build tag `docker`, so `./le test integration docker-peers` runs it
against the host Docker daemon with `ZE_REQUIRE_DOCKER=1`. Run it alone through
native admission:

```bash
ZE_REQUIRE_DOCKER=1 CGO_ENABLED=0 ./le --name image-retention job run label image-retention command \
  go test -tags docker -count=1 ./internal/le/interoplab \
  -run '^TestDockerBuildRetainsImageAcrossRetag$'
```

Neither it nor `TestKilledLabRunIsCleanedByNextStart` sets a bound of its own.
Each build takes the wrapper's machine bound, and the test's context ends ten
seconds before the deadline that `go test -timeout` sets. A one-minute build
bound once failed the retention test under `docker-peers`, which runs every
docker package in parallel.
<!-- source: internal/le/interoplab/image_retention_docker_test.go -- TestDockerBuildRetainsImageAcrossRetag -->
<!-- source: internal/le/interoplab/deadline_docker_test.go -- testDeadlineContext -->
<!-- source: internal/le/test/integration/dockerpeers.go -- dockerPeersArgv, requireDockerEnvironment -->

`internal/le/interoplab` stays out of the QEMU guest population because of
`TestDockerKernelCheckOnThisHost` alone: it judges the kernel of the daemon the
host uses, which a guest cannot stand in for.
<!-- source: internal/le/test/qemu/alltests.go -- excludedIntegrationPackages -->

Daemons start conditionally: FRR if `frr.conf` exists, BIRD if `bird.conf` exists,
GoBGP if `gobgp.toml` exists. This means each scenario only runs the daemons it needs.
BIRD starts with IPv6 enabled, as FRR always does, only when rendering wrote a
lab IPv6 address into its `bird.conf`: the base prefix `fd00:1e:0::` replaced by
the lab network's, or a link-local placeholder. The render records each file it
wrote one into (`scenarioRendering`), and the decision reads that record rather
than the rendered text, which names the lab's prefix and not the base one.
A `ze-peer.conf` starts a second Ze daemon, the peer `ze-peer`, where no
third-party daemon can serve the scenario (`ospf-multiaf-v4-frr`: FRR ospf6d has
no IPv4-unicast address family). It starts the way the Ze under test does
(`zeDaemonPeer`), with the CLI user the checkers log in as appended to its
config, and takes FRR's host 3, so a scenario carrying both `frr.conf` and
`ze-peer.conf` is refused.
<!-- source: internal/le/interoplab/bgp/prepare.go -- ipv6Sysctls, zeDaemonPeer, scenarioPeers, scenarioRendering, renderScenario -->

The `ospf-multiaf-v4-frr` checker reads the peer Ze's own views: its address-family
listing names `ipv4-unicast` at Instance ID 64, its `show ospf ipv6 neighbor
address-family ipv4-unicast` holds the Ze under test (router-id 172.30.0.2) Full,
tagged with that address family, and its kernel then holds Ze's redistributed
10.99.0.0/24 through Ze's lab address.
<!-- source: internal/le/interoplab/bgp/checkers.go -- scenarioOperations ospf-multiaf-v4-frr -->

**A scenario directory is NAMED, never numbered** (owner directive, 2026-08-24).
Run order is lexical by scenario directory name and no scenario depends on it.
The rule and its reasoning live in `ai/rules/interop-and-goal-validation.md`,
which is always-on, so a spec author planning a scenario meets it without
opening this page.

### The exact grant-set check

Each lab's privilege test (`TestL2TPLabPeersRunWithoutPrivilege` and its
PPPoE, IPsec and RSVP-TE siblings, the deployment proofs' container tests and
the release-candidate container test) compares a container's whole grant set
with the set its daemon needs, through `internal/le/interoplab/grantcheck`. A
check that only looked for the wanted grants would pass a container that also
held `--cap-add ALL` or `--privileged`; comparing the whole set fails on any
extra.

`grantcheck.Parse` reads a `docker create` or `docker run` argv (a detached
lab container starts as `docker create --pull=never`, then `docker start`), or
a lab peer's extra arguments,
in every spelling Docker reads (`--flag value`, `--flag=value`, a short flag
with its value joined or separate, combined short booleans). A flag that can
widen what the container may do fills one list: capabilities, devices,
security options, sysctls, host namespaces, networks, device cgroup rules,
mounts, or other grants (`--user`, `--volumes-from`, `--runtime` and the like).
`--privileged` counts in any spelling Docker reads as true. A flag classified
as no grant (`--name`, `--env`, `--rm`, `--pull`...) is skipped. Every other flag is
unclassified, and `grantcheck.Problems` reports each one whatever the wanted
set, so a flag nobody classified fails the check rather than passing unread:
classifying it is an edit to `grantFlags` or `nonGrantFlags`. A leading
`docker` is skipped, reading stops at `--` or at the image, and an argv that
opens with any other word is refused, because reading would stop there before
a single flag.

`grantcheck.ParsePeer` adds a lab peer's declared capabilities, its AppArmor
profile and its mounts. A read-only mount of a file whose source, symlinks
resolved, lies strictly inside the checkout or the system temporary directory
(`grantcheck.StagedRoots`) is the lab staging its daemon's own config and is no
grant. A writable mount, a directory, a unix socket, a root itself, a source
whose symlinks do not resolve, or a source anywhere else is a mount grant the
want must name. Every lab mounts files only, and a directory is refused because
what it holds, a socket included, reaches the container unread.

<!-- source: internal/le/interoplab/grantcheck/grantcheck.go -- Grants, Parse, ParsePeer, Problems, StagedRoots, stagedInside, resolvePath -->

### Container Addresses

| Daemon | IP | Container |
|--------|----|-----------|
| Ze | 172.30.0.2 | `ze-iop-ze-<pid>` |
| FRR | 172.30.0.3 | `ze-iop-frr-<pid>` |
| BIRD | 172.30.0.4 | `ze-iop-bird-<pid>` |
| GoBGP | 172.30.0.5 | `ze-iop-gobgp-<pid>` |
| Raw injector | 172.30.0.9 | `ze-iop-inject-<pid>` |
| Compiled strict speaker | 172.30.0.10 | `ze-iop-speaker-<pid>` |
| Compiled strict speaker (2nd) | 172.30.0.11 | `ze-iop-speaker2-<pid>` |
| StayRTR | 172.30.0.12 | `ze-iop-stayrtr-<pid>` |
| pmacct `pmbmpd` | 172.30.0.13 | `ze-iop-pmacct-<pid>` |
| StayRTR standby cache | 172.30.0.14 | `ze-iop-stayrtr-standby-<pid>` |
| Second FRR (`frr-sink.conf`) | 172.30.0.15 | `ze-iop-frr-sink-<pid>` |
| Mock IRR server (`irr-server`) | 172.30.0.16 | `ze-iop-irr-<pid>` |
| Mock PeeringDB (`peeringdb-server`) | 172.30.0.17 | `ze-iop-peeringdb-<pid>` |
| freeRouter (`freertr-sw.txt`) | The addresses its own configuration names, on its own MAC | `ze-iop-freertr-<pid>` |

Container names include the runner PID, which prevents name collisions.
Runs that share a fixed subnet or staged binary paths must run serially.

<!-- source: internal/le/interoplab/bgp/prepare.go -- container naming, IP addresses -->

The table gives the fixture addresses, which the runner rewrites onto its selected
network. IPv6 scenarios also receive host addresses on a selected /64.

The runner uses `172.30.0.0/24` unless another Docker network holds it, and then
takes the next free /24. The Ze container receives the selected network in
`INTEROP_NETWORK`, and the compiled announcement plans move their next hops and
peer selectors onto it. A process helper that finds no usable value there refuses
to announce. An injected NEXT_HOP written as hex in `inject.msg` moves onto the
selected network too. A checker must take each lab address it expects from that
network. To run a scenario on another /24, set `ZE_INTEROP_SUBNET_PREFIX`, for
example `172.30.1.` with the final dot.

<!-- source: internal/le/interoplab/bgp/helper.go -- labAddresses, newLabAddresses -->
<!-- source: internal/le/interoplab/bgp/prepare_inject.go -- renderInjectedNextHops -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- networkHostAddress -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- subnetCandidates, scenarioPeers -->

A scenario file may carry a link-local placeholder. Each one renders to an
`fe80::` address whose interface identifier holds the first six bytes of the
selected IPv6 lab prefix and, in its last byte, the host number of the container
that owns it:

| Placeholder | Owner | Host |
|-------------|-------|------|
| `@ZE_LINK_LOCAL@` | `ze` | 2 |
| `@FRR_LINK_LOCAL@` | `frr` | 3 |
| `@FRR_SINK_LINK_LOCAL@` | `frr-sink` | 15 |

The placeholders, their hosts and the renderer are declared once, in
`internal/test/labconfig` (`LinkLocals`, `RenderLinkLocals`), outside
`internal/le` so the repository config sweep (`TestRepositoryConfigsValidate`)
renders a scenario's `ze.conf` exactly as the lab does before validating it.
The IPsec lab's `%%PKI_B64:<file>%%` placeholder renders there too
(`RenderPKIPlaceholders`, reading the scenario's `pki` directory or the shared
`test/interop-ipsec/pki`, `FindPKIDir`).

Teraplane's configuration opens on `system { ... }`, a root Ze has too, so the
sweep cannot tell from the text that a scenario's `teraplane.conf` is not a Ze
config. `internal/test/labconfig` declares the file name once
(`TeraplaneConfigFile`): the lab mounts that file into the Teraplane container,
and the sweep leaves it out and logs it by name.

<!-- source: internal/test/labconfig/labconfig.go -- LinkLocals, RenderLinkLocals, RenderPKIPlaceholders, FindPKIDir -->
<!-- source: internal/test/labconfig/peer.go -- TeraplaneConfigFile -->

When any file of the scenario carries a placeholder, its owner's start is
wrapped: `/bin/sh` assigns the address to `eth0` with `nodad`, then execs the
start it replaced (Ze's `ze`, or FRR's image entrypoint `/sbin/tini` with its
command `-- /usr/lib/frr/docker-start`). The daemon's first interface snapshot
therefore already holds the address. A placeholder also selects an IPv6 lab
network, because the address is built from its prefix. So does a `ze.conf`
that opens an `address-family` block inside its `ospf` block, in either
spelling the parser accepts (`address-family ipv6 { ... }` or
`address-family { ipv6 { ... } }`), because every family there is an OSPFv3
instance sending from an IPv6 link-local, and Docker disables IPv6 on `eth0`
of a network without it (`zeRunsOSPFv3` reads block paths, so a comment
selects nothing). So does a `ze.conf` that opens an `ipv6-unicast` entry of
an `address-family` list inside its `isis` block (`zeRunsISISIPv6`), because
an IS-IS Hello's IPv6 Interface Address TLV carries link-local addresses only
(RFC 5308 Section 2). So does an FRR config (`frr.conf`, `frr-<role>.conf`)
with an `address-family ipv6 ...` statement or an `ipv6 router isis`
statement (`frrNeedsIPv6`): FRR 10.7.1's `bgp_zebra_nexthop_set` ends an IPv4
session over a directly connected interface with no IPv6 link-local with FSM
Error once the peer has an IPv6 address family configured, where 10.3.1 let it
through. The scenario's name decides nothing.

A scenario's prestart is Go, not a scenario file: its register file adds an
`ownerPrestarts` entry, one shell fragment per link-local owner, to
`scenarioPrestarts` under the scenario's name. The interop tree carries no
interpreted helper (`TestInteropTreeUsesOnlyCompiledHelpers`), so the harness
compiled into `le` holds it. The fragment's link-local placeholders render as
they do in the scenario's files, and it runs inside that owner's wrapper, under
`sh -e`, after the scenario's links (below) and the `eth0` assignment, and before
the image's own start. It is where a
scenario builds what must exist before its daemon sends a packet: a second
link, a link-local on it, an nft table. A prestart for an owner whose
placeholder no scenario file carries would never run, so preparation refuses
it by name rather than skipping it.

A scenario that needs an extra lab address on a peer's `eth0` before the daemon
starts declares it in `scenarioHostAddresses`, as a peer and a host number.
`addHostAddresses` renders the address on the run's subnet and puts its
`ip address add` at the head of that peer's prestart, and refuses a declaration
that names a peer the scenario does not start. `ldp-backoff-clear-frr` declares
ze's .250 transport address there.
<!-- source: internal/le/interoplab/bgp/prepare.go -- scenarioHostAddresses, addHostAddresses -->
<!-- source: internal/le/interoplab/bgp/register_ldp_backoff_clear.go -- the declaration -->

`bgp-rfc2545-linklocal-nexthop-frr` uses IPv6 host 2 for Ze and host 3 for FRR:
the speaker, its on-link global next hop and the recipient share ONE IPv6 subnet,
not separate IPv4 and IPv6 connected prefixes. Its `ze.conf` carries
`@ZE_LINK_LOCAL@`, so the advertised link-local next hop belongs to the same
router as the global address.
The checker requires FRR to decode the global-plus-link-local pair and install
the on-link route via that owned link-local address. A second prefix uses an
off-link global next hop and must decode as global-only; the IPv6 session must
remain established after both assertions. These are two routes on one session,
not identical UPDATEs differing only in their next-hop length.
<!-- source: internal/le/interoplab/bgp/prepare.go -- prepareScenario, renderScenario, needsIPv6, zeRunsOSPFv3, zeRunsISISIPv6, frrNeedsIPv6, linkLocalOwners, linkLocalAt, ownerPrestarts, scenarioPrestarts, renderPrestarts, linkLocalPrestart -->
<!-- source: internal/le/interoplab/bgp/check_rfc.go -- checkRFC2545NextHops -->

`bgp-rfc2545-third-party-linklocal-frr` is the same sentence for a next hop that
names another router. A second FRR, `frr-sink` (IPv6 host 15), runs no BGP and
carries no link-local placeholder, so it owns exactly the one link-local its
kernel gave `eth0`. The checker reads that address from the container's
`/proc/net/if_inet6` and its MAC from `/sys/class/net/eth0/address`, then pings
frr-sink's global and link-local from Ze's container, so Ze's kernel learns
both by Neighbor Discovery. It requires `ip -j -6 neigh show dev eth0` in Ze's
container to bind both addresses to that MAC, with no second link-local on it:
any other table is a lab that cannot discriminate and fails there, not later.
It then runs `send bgp * update text ... nhop <frr-sink's global>` through
`ze cli` and requires FRR to decode frr-sink's global then frr-sink's
link-local, and to install the route through that link-local. Ze's `ze.conf`
sets no `link-local` leaf, so the second address can only come from Ze's
neighbor table. The config is BGP-only, with no `interface` block, so the
scenario also proves that Ze follows the table when no interface monitor
runs: frr-sink resolves after the session is up, and only the reactor's
neighbor table watch makes Ze read the table again. The announce is resent
each round of the 60 second wait, because the watch signal that refreshes
Ze's table read can race the first send; a resend is an implicit replace, and
a Ze that never adds the router's link-local fails every round.
<!-- source: internal/le/interoplab/bgp/check_rfc2545_third_party.go -- checkRFC2545ThirdPartyLinkLocal, thirdPartyIdentity, resolveThirdParty -->
<!-- source: internal/le/interoplab/bgp/check_rfc2545_third_party_predicate.go -- onlyLinkLocal, requireNeighborPair, parseContainerMAC -->

Typed checker queries and their expected JSON field values are rendered onto the
same selected network. Rendering clones the expected-field map so concurrent or
later runs cannot change the registered scenario's addresses. In `inject.msg`,
literal UPDATE sends also receive the selected lab address in IPv4 NEXT_HOP
and MP_REACH next-hop fields, including the address after a VPN RD. The
renderer validates the envelope and attribute sequence before changing either
field. RDs, IPv6 addresses, NLRI and unrelated attributes remain intact.
Malformed framing and duplicate attribute codes remain unchanged,
preserving negative protocol fixtures rather than repairing them.
<!-- source: internal/le/interoplab/bgp/check_engine.go -- rewriteOperation -->
<!-- source: internal/le/interoplab/bgp/prepare_inject.go -- renderInjectedNextHops, renderInjectedNextHop -->

The IPsec, L2TP, PPPoE and RADIUS labs mount only Ze's input configuration file
read-only. Its parent `/etc/ze` belongs to the container and remains writable,
so `start /etc/ze/ze.conf` creates its database tree there without writing to
the scenario source directory. Each new container gets its own tree.
<!-- source: internal/le/interoplab/ipsec/ipsec.go -- prepareScenario -->
<!-- source: internal/le/interoplab/l2tp/l2tp.go -- zePeer -->
<!-- source: internal/le/interoplab/pppoe/scenarios.go -- prepareZeClient, prepareZeAccessConcentrator -->
<!-- source: internal/le/interoplab/radius/radius.go -- zePeerConfig -->

The deployment L2TP PPP proof uses a private `/tmp` directory owned by its
invoking user and writes Ze's explicit configuration beneath `ze/`. VPP stages
each input from the host scratch mount into `/run/ze/<scenario-config>/` inside
the container, where its explicit `ze.conf` and database tree live together.
The root daemon cannot use a database directory beneath a mount owned by another
user. A scenario's disable-and-restart check recopies the new input into the
same private directory before each start.
<!-- source: internal/le/test/deployment/l2tppppinputs.go -- writeInputs -->
<!-- source: internal/le/test/deployment/vppiface.go -- writeScratch, stageConfig, daemonExec -->
<!-- source: internal/le/test/deployment/vppevidence.go -- writeConfig, evidenceDaemonExec -->

After the native L2TP PPP proof has negotiated IPCP and carried traffic, it
injects an LCP Configure-Request from the peer namespace into the existing
kernel L2TP session. The packet uses that session's live tunnel/session IDs and
UDP endpoints. [RFC 2661 section 3.1](https://www.rfc-editor.org/rfc/rfc2661#section-3.1)
says, “Tunnel ID in each message is that of the intended recipient, not the
sender,” and gives the same rule for Session ID.
[RFC 1661 section 3.4](https://www.rfc-editor.org/rfc/rfc1661#section-3.4)
says, “The receipt of the LCP Configure-Request causes a return to the Link
Establishment phase from the Network-Layer Protocol phase or Authentication
phase.” Its section 4.1 specifies `tld,scr,sca/8` for an acceptable request in
Opened. The independent xl2tpd/pppd peer then renegotiates LCP and IPCP; a
credentialed input must also complete a fresh authentication exchange.
`ZE_L2TP_PPP_SCENARIO=no-auth` is the default. Select `chap-md5` to use the
existing local credential handler and require CHAP-MD5 on both negotiations.

Each namespace must have exactly one kernel tunnel and one nonzero-ID data
session. xl2tpd's kernel path also creates a tunnel-management PPPoL2TP socket:
[Linux `pppol2tp_connect`](https://github.com/torvalds/linux/blob/v6.8/net/l2tp/l2tp_ppp.c)
registers its local/peer session IDs as zero, without a PPP channel, and
[`l2tp_nl_cmd_session_dump`](https://github.com/torvalds/linux/blob/v6.8/net/l2tp/l2tp_netlink.c)
enumerates it alongside the data session. The proof validates this optional
management record separately: both session IDs must be zero, both tunnel IDs
must match the live tunnel, and no duplicate management record or second data
session is accepted. Management presence is part of the before/after identity;
its zero IDs never become injection targets.

The proof records the pppd log offset, Ze observation counts and both kernel
transport identities before injection. Only later request/Ack exchanges,
authentication when selected, route withdrawal/reinjection and address
assignment can satisfy the restart assertion. Both namespaces must retain
their original transport identities, recover their negotiated kernel addresses
and deliver all three interface-bound ping replies in each direction. Finally,
the peer leaves first and the proof requires another route withdrawal and
ordinary kernel cleanup. Injection uses Python 3's standard-library raw IPv4
socket and requires `CAP_NET_RAW` in addition to the namespace/PPP privileges.
The boundary JSON and peer log remain in the scratch directory on failure.
Raw tunnel/session listings are also printed before the restart identity check
returns, while both peers are still running. Later general diagnostics run
after deferred peer/daemon cleanup; their empty kernel state or pppd SIGTERM
must not be read as the state that caused an earlier assertion to fail.
<!-- source: internal/le/test/deployment/l2tpppprestart.go -- assertLCPRestart, awaitL2TPPPPWithdrawal -->

The credentialed carrier then starts another xl2tpd/pppd peer with a wrong
secret against the same daemon. It requires a matching CHAP
Challenge/Response/Failure exchange, a local rejection, and session teardown.
After the rejection boundary, neither the rejected peer's log nor new Ze
observations can show network admission. PPP units, L2TP data sessions and
subscriber routes must disappear before the proof stops the rejected peer.
The control tunnel and its validated zero-ID management context may remain
until that peer exits; they cannot stand in for a surviving PPP data session.
<!-- source: internal/le/test/deployment/l2tppppauth.go -- assertWrongSecret, l2tpPPPCHAPRejected, l2tpPPPRejectedState -->

### Separate links between daemons

Every container sits on the lab bridge's untagged `eth0`, so a protocol that
finds its neighbors by multicast (IS-IS, OSPF, PPPoE discovery) meets every
daemon of the scenario there. A scenario that must keep peers apart declares
links in the shared core, whatever suite it belongs to: `ScenarioPlan.Links`,
one `interoplab.Link` per link with its name, its VLAN, an optional IPv4
prefix of at most /24, an optional IPv6 /64, and its members, which are the
names of any planned peers, whatever image they run. A link with no prefix is
a pure layer-2 segment, which a PPPoE session or a LAN that DHCP numbers
needs. A member reaches its Nth link as `eth<N>`, N its ordinal among the
links it joins in declaration order, at its host number on each prefix (the
IPv6 address `nodad`), and the scenario's files name those devices and
addresses. A checker reads them from `CheckContext.Member` rather than from a
literal. Two fields cover an end the harness does not number. `Devices` gives
a member, on that link only, the device name a file the harness does not
write already names (a daemon configuration, a checker that takes the device
down); the member's other links keep `eth<N>`, numbered with no gap.
`External` names a planned peer that terminates the link in its own stack on
no device the harness builds, as freeRouter does: `rawInt.bin` hands every
frame of its container's `eth0`, tagged ones included, to the jar, whose own
configuration holds the VLAN subinterface and its address. The external end
joins no wrapper and holds no membership, so a link with one needs only one
member.

`runScenario` builds one start wrapper per peer that joins a link or carries a
`PeerConfig.Prestart`: the links first, then the prestart (the BGP suite's
eth0 link-local and its scenario prestarts are such prestarts), then the
image's own entrypoint and command, read once per image from the pinned
image (`docker image inspect`), in exec form or shell form. The daemon's first
hello therefore already goes out on its links. Before any container starts,
the scenario is refused when a link cannot be built as declared: a VLAN
outside 1 to 4094 or used twice, an IPv4 prefix longer than /24, an IPv6
prefix that is not a /64, fewer than two ends (an external end counts), a
member named twice, a member or external end the scenario does not plan, an
external end that is also a member, or a device name a member cannot hold
(one for a peer that is not a member, anything but 1 to 15 lowercase letters
and digits, `eth<N>`, `lo`, or a name the member already holds on another
link), because that link would carry nothing and
the checker would read a silent lab as the daemon's fault. Each refusal names
the link, the fault and the fix. A member's image is probed once for `sh` and
`ip`, and an image lacking either is refused naming its Dockerfile. A scenario
with no links runs every daemon on `eth0` alone.
<!-- source: internal/le/interoplab/link.go -- Link, LinkMembership, ValidateLinks, validateLink, validateLinkExternal, validateLinkDevices, LinkMemberships, linkScript, parseImageStart, ComposeStart, wrapStart, linkToolRefusal -->
<!-- source: internal/le/interoplab/lab.go -- ScenarioPlan, CheckContext.Member, runScenario, wrapStarts -->
<!-- source: internal/le/interoplab/docker.go -- PeerConfig, ImageStart, probeLinkTools -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- prepareScenario, linkDeclarations, linkLocalPrestart -->

`isis-import-policy-frr` declares two links: FRR-A (`frr`) meets Ze on VLAN 101
(`10.101.0.0/24`, Ze's `eth1`) and FRR-B (`frr-sink`) on VLAN 102
(`10.102.0.0/24`, Ze's `eth2`). FRR-A originates the hidden prefix
10.77.1.0/24 and the control 10.77.2.0/24; Ze's `isis filter import` rejects
the first. The checker requires both adjacencies; the control in Ze's
`show rib | best` and kernel FIB and the hidden prefix absent from both, read beside
the control; both prefixes in Ze's `show rib isis`, the SPF result the
chain runs after (`show isis database | recursive` prints TLV values as hex, so it
cannot be searched for a prefix); the JSON of
`show rib <p>` with the hidden prefix's one IS-IS row `hidden`, its
`hidden-reason` `isis import` and `attributes.hidden-by` `source`, and the
control's one row selected and not hidden; and last, FRR-B's `show ip route <p> json` with
a selected IS-IS route for BOTH prefixes through Ze's `10.102.0.2`. FRR-B's
only neighbor is Ze, so that last assertion is the proof that Ze still floods
the LSP whose prefix its own import chain hid.
<!-- source: internal/le/interoplab/bgp/check_import_policy.go -- checkISISImportPolicy, waitRIBCandidates, waitFRRISISRoute -->
<!-- source: internal/le/interoplab/bgp/check_rib_candidates_predicate.go -- ribCandidatesVerdict, frrISISRouteVerdict -->
<!-- source: internal/le/interoplab/bgp/register_import_policy.go -- the linkDeclarations entry -->

`ospf-import-policy-bird` reads the same JSON per path: the tagged external
10.88.1.0/24 holds exactly an OSPF path at the distance 200 the modify set,
not selected, and a selected static path at 150; the untagged 10.88.2.0/24 a
selected OSPF path at 110 and a static path at 150. Every field is judged on
its own path, so the static path's 150 cannot stand for the OSPF path's
distance.
<!-- source: internal/le/interoplab/bgp/check_import_policy.go -- checkOSPFImportPolicy -->

Each import scenario has an internal and a `-forked` system-RIB variant.
The shared wrapper checks the daemon PID, configured owner's Running state
and commands, then observes actual subprocess placement through procfs. The
forked case requires one descendant running `ze plugin rib`; the internal
case requires none. Both retain the original import, distance and flooding
assertions.
<!-- source: internal/le/interoplab/bgp/check_import_policy_placement.go -- checkImportPolicyPlacement, checkISISImportPolicyForked, checkOSPFImportPolicyForked -->
<!-- source: internal/test/fixture/sysrib_execution_fixture.go -- sysribExecutionPluginChildren, sysribExecutionPluginPlacement -->

Both OSPF variants also require BIRD's untagged `10.88.3.0/24` in Ze's SPF
result and hidden centrally at distance 110. It must be absent from system
and kernel routes beside the installed `10.88.2.0/24` control. The IS-IS
wrapper reads both FRR versions and consumed image identities. The OSPF
wrapper reads BIRD's version and image identity. Checker unit tests exercise
these predicates, but do not establish a successful live peer run.
<!-- source: internal/le/interoplab/bgp/check_import_policy_placement.go -- checkOSPFImportCentral, checkISISImportPeerIdentity -->

`isis-import-policy-reload-frr` and its `-forked` twin prove that a reload
re-judges the IS-IS paths the Loc-RIB already holds. One FRR meets Ze on
`eth0` and originates the same two prefixes; `ze.conf` carries the same
rejecting chain and `ze-reload.conf` is that file without it. The checker
reads the hidden verdict as above, then a settled reading of Ze's
`show isis neighbor` (each adjacency up) and `show isis database` (each LSP's
level, ID, sequence number and checksum, lifetime left out), taken once three
reads 10 s apart agree. It reloads into `ze-reload.conf` and waits for the
hidden prefix's path to be selected and the prefix to reach `show rib | best` and the
kernel FIB, then reloads back into `ze.conf` and waits for it to be hidden
again at every layer. After each reload the settled reading must equal the
first. FRR's config never changes and a sequence number only grows, so that
equality proves no LSP was originated again and no adjacency went down: the
change came from the reload's re-judging (`locrib.PublishPolicy`), not from a
fresh advertisement. Both scenarios passed on 2026-11-14 and each went red that
day under one removed line of `dispatchReselected`, on a rebuilt Ze image: the
plain scenario at its relaxed reload with the re-admission dispatch removed
(the prefix never reached `show rib | best`), the forked one at its tightened reload
with the hide dispatch removed (the prefix stayed installed).
<!-- source: internal/le/interoplab/bgp/check_import_policy_reload.go -- checkISISImportReload, waitISISSettledState, parseISISRouterState, isisRouterStateMoved -->
<!-- source: internal/le/interoplab/bgp/register_import_policy.go -- the reload specialCheckers entries -->

Run one scenario on Ze's Docker-host system with the native action below.
Select each of `isis-import-policy-frr`, `isis-import-policy-frr-forked`,
`isis-import-policy-reload-frr`, `isis-import-policy-reload-frr-forked`,
`ospf-import-policy-bird` and `ospf-import-policy-bird-forked` separately.
Retain `isis-export-policy-frr` and `ospf-export-policy-frr` as export controls.

```bash
./le test qemu docker-lab lab 'test integration interop' env 'INTEROP_SCENARIO=isis-import-policy-frr'
```
<!-- source: internal/le/test/qemu/actions.go -- dockerLabParameters -->
<!-- source: internal/le/test/qemu/dockerlab.go -- runDockerLab, dockerLabHostArgv -->
<!-- source: internal/le/interoplab/bgp/register_catalog.go -- selectorVariable -->

The action boots Ze's image, probes the guest Docker engine and runs the
selected lab through its host runner. When validating uncommitted checker
changes, use the launcher's `--name` form. Its inherited build identity keeps
the child launcher on the same current-tree build. A registered scenario is
a proof target until its live run and discrimination results are retained.
<!-- source: internal/le/test/qemu/dockerlab.go -- dockerLab, dockerLabEnviron, runHostLe -->
<!-- source: le -- ZE_LE_BUILD_NAME, named working-tree build -->

`isis-dualstack-frr` proves that FRR installs an IPv6 route from Ze's IS-IS.
Both routers hold the lab's own IPv6 prefix as a connected route, so FRR can
never install an IS-IS route for it. Ze's loopback therefore carries
`2001:db8:d5::1/128`, added before Ze starts, and the checker requires that
prefix in FRR's `show ipv6 route isis`.
<!-- source: internal/le/interoplab/bgp/prepare_isis_dualstack.go -- prepareISISDualStackPeers, isisDualStackZePrefix -->

`ospf-lfa-frr` and `ospf-ti-lfa-frr` declare two links between Ze and FRR: the
primary on VLAN 111 (`10.111.0.0/24`, `eth1`, OSPF cost 10 in Ze) and the backup on
VLAN 112 (`10.112.0.0/24`, `eth2`, cost 20 in Ze). OSPF does not run on `eth0`, the
parent of both. FRR's loopback holds `172.30.255.3/32`. The checker requires
that prefix in Ze's `show rib ospf | fast-reroute` with FRR's address on the
backup link as its backup, takes FRR's primary device down, and requires Ze to
ping the loopback again. A pass proves the computed backup and OSPF's
reconvergence, and it proves no local repair: no FIB writer activates a backup yet.
FRR 10.7.1's ospfd computes TI-LFA alone (`fast-reroute ti-lfa`), so
`ospf-lfa-frr` proves Ze's computation and not an agreement between the two.
FRR uses the same costs as Ze in `ospf-lfa-frr`, and cost 10 on both links in
`ospf-ti-lfa-frr`. By its source, FRR 10.7.1's ospfd aborts when TI-LFA protects the
cheaper of two parallel links to one neighbor: `get_reverse_distance` gives both the
cost of the first, and `ospf_ti_lfa_find_q_node` then walks past the end of the
post-convergence path. `TestTILFAScenarioCostsFRRLinksAlike` keeps the two FRR costs equal.
<!-- source: internal/le/interoplab/bgp/register_ospf_fast_reroute_test.go -- TestTILFAScenarioCostsFRRLinksAlike -->
<!-- source: internal/le/interoplab/bgp/register_ospf_fast_reroute.go -- the linkDeclarations entries -->
<!-- source: internal/le/interoplab/bgp/check_special.go -- checkOSPFFastReroute, fastRerouteProtected -->

`bgp-holdtime-deadpeer-frr` proves that Ze ends a session whose peer went
silent. Both ends use one Hold Time, so FRR must keep hearing Ze while Ze hears
nothing, or FRR's own timer can expire first. An nft table in Ze's container
therefore sets the receive window Ze advertises to zero: FRR's kernel holds its
KEEPALIVEs and still acknowledges Ze's. Ze must log Hold Timer Expired 6 s to
13.5 s later, and FRR must report `BGP Notification receive` with that reason,
which it records only for a NOTIFICATION it read. The session must then return.
<!-- source: internal/le/interoplab/bgp/check_special.go -- checkHoldtimeDeadPeer, frrReceivedHoldExpiry -->

### IGP export-policy scenarios

`isis-export-policy-frr` and `ospf-export-policy-frr` read an IGP export
chain's verdicts and sets out of FRR, one JSON answer per assertion, so every
absence sits beside the presences that prove the query saw Ze's routes.

In `isis-export-policy-frr` Ze redistributes three static routes into IS-IS
under `isis filter export { filters [ loopbacks tagged-loopback-metric ]; final
accept; }`: a prefix-list accepting only /32s, then a modify that sets metric 77
on tag 300. FRR's `show ip route isis json` must hold 10.66.0.1/32 through Ze
at 87 (FRR's pinned link metric 10 plus 77), 10.66.0.2/32 at 110 (10 plus Ze's
default 100), and no 10.66.1.0/24.

In `ospf-export-policy-frr` Ze redistributes three static routes into OSPFv2
under `ospf filter export { filters [ ospf-export-refused ospf-export-tagged ];
final accept; }`. FRR's `show ip ospf database external json` must hold exactly
one LSA from Ze's router ID 10.255.0.2 for 10.67.1.0/24 at metric 50, E1, tag
200 (the modify's sets on the route tagged 100), one for 10.67.2.0/24 at the
defaults (metric 20, E2, tag 0), and none for the rejected 10.67.3.0/24. The
predicate collects every object carrying a `linkStateId` wherever FRR nests it,
in a bounded iterative walk.
<!-- source: internal/le/interoplab/bgp/check_export_policy.go -- checkISISExportPolicy, checkOSPFExportPolicy, waitFRRVerdict -->
<!-- source: internal/le/interoplab/bgp/check_export_policy_predicate.go -- isisExportPolicyVerdict, ospfExportPolicyVerdict, ospfExternalLSAs -->
<!-- source: internal/le/interoplab/bgp/register_export_policy.go -- specialCheckers entries -->

### Scenario Structure

Each scenario is a directory under `test/interop/scenarios/`:

```
scenarios/bgp-ebgp-ipv4-frr/
  ze.conf        # Ze configuration (required)
  frr.conf       # FRR configuration (starts FRR container)
```

Every directory has one typed checker in `internal/le/interoplab/bgp`. The
catalogue uses explicit operations for ordinary session, route, adjacency, log,
and negative assertions, plus bespoke checkers for scenarios whose control flow
cannot be represented as an ordered operation list.

Scenario-local `register_*.go` files can register bespoke checkers. The
conditional-MED checker runs its four original baseline operations unchanged,
then correlates collector events without adding an operation kind to the engine.
<!-- source: internal/le/interoplab/bgp/register_med_pmacct.go -- init -->

A bespoke checker is written in two halves. The body in `check_rfc.go` does the
lab I/O and numbers each assertion, so a failure names the assertion that found
it. The pure predicate in `check_rfc_predicate.go` takes the text or the decoded
JSON a peer daemon produced, holds no lab handle, and decides. The split is what
lets `TestBespokeCheckerBranches` drive both polarities of every predicate in
seconds with no container.
<!-- source: internal/le/interoplab/bgp/check_rfc_predicate.go -- pure predicates -->
<!-- source: internal/le/interoplab/bgp/check_rfc.go -- tagged checker bodies -->

A body MUST NOT call `checkScenario` (`check_engine.go`). That function answers
`scenario %s has no typed assertions` for every name absent from
`scenarioOperations`, and a bespoke name is absent from that table by design, so
the call is an error that always fires and every line under it is unreachable.

### Optional sidecars

A scenario directory may also carry files that start extra containers before Ze:

| File | Sidecar | Purpose |
|------|---------|---------|
| `inject.msg` | `le test peer` (raw injector, 172.30.0.9) | Drive Ze with wire bytes no conforming daemon would emit. An optional `inject-args` file adds flags. Because the injector and Ze start before the peer daemons, an early route exercises Ze's replay-on-peer-up path. |
| `speaker-args` (and optional `speaker2-args`) | `le test interop-bgp speaker` (172.30.0.10; second at 172.30.0.11) | Dial Ze with an independent strict peer. The compiled speaker negotiates the requested families and ADD-PATH mode, frames BGP itself, applies the named native oracle, and writes a structured verdict to container logs. It catches wire output that Ze's own lenient decoder could accept. A scenario whose preparation calls `addThirdSpeaker` also takes `speaker3-args` (172.30.0.15). |
| `vrps.json` | StayRTR (172.30.0.12:8282) | Serve RPKI VRPs from a real third-party cache, so Ze is the RTR client of an implementation that is not its own. The typed checker asserts each per-prefix validation answer, not merely the RTR session. |
| `vrps-standby.json` | A second StayRTR, `stayrtr-standby` (172.30.0.14:8282), same image | Serve a different VRP set from a second cache, so the scenario can observe which cache Ze validates against as the preferred one stops and starts (`rtr-stayrtr-preference`). |
| `dnsmasq.conf` (and optional `dnsmasq-b.conf`) | dnsmasq DHCPv4 server (172.30.0.20; second at 172.30.0.21), `test/interop/Dockerfile.dnsmasq` | Serve Ze's DHCPv4 client from an implementation Ze did not write. The checkers of `dhcpv4-renew-nak-dnsmasq` and `dhcpv4-rebind-two-servers-dnsmasq` count the DHCP messages in dnsmasq's `log-dhcp` output and read Ze's eth0 addresses. The renew-NAK checker writes a reservation into the container's own `/run/dhcp-hosts` and reloads it with SIGHUP; the rebind checker stops the server that granted the lease. `dhcpv4-ntp-servers-late-dnsmasq` reads Ze's NTP servers after a reload adds the `ntp` block to a Ze that already holds the lease. |
| `knot.conf` (with `lab.example.zone`) | Knot DNS `knot` (172.30.0.40) and the LAN host `dnsclient` (172.30.0.42), both from `test/interop/Dockerfile.knot`; `dnsclient` runs only `sleep`, holds NET_ADMIN for dhcpcd, and starts with `net.ipv4.conf.default.promote_secondaries=1`, because dhcpcd's Linux `if_init` writes that sysctl for eth0 unless it already reads 1 and `/proc/sys` is read-only in the container | Serve the lab zone `lab.example.` from an authoritative server Ze did not write, and query Ze's LAN DNS resolver from a separate host with Knot's `kdig`. The checkers (`check_dns_resolver.go`) parse kdig's default output (status, header flags, the answer RRset without TTLs) in `check_dns_resolver_predicate.go`. `dns-resolver-dhcp-lan` has `dnsclient` lease the one pool address 172.30.0.60 from Ze's DHCP server with dhcpcd, holds the dumped lease's `domain_name_servers` to exactly Ze's address, resolves through that server from the leased address, and requires REFUSED from the host's other address, outside `allow-from` |
| registered for `dhcpv4-server-shared-segment-dhcpcd` (`register_dhcp_shared_segment.go`) | The LAN host `dhcpclient` (172.30.0.43) from `test/interop/Dockerfile.knot`, running only `sleep`, with NET_ADMIN and `promote_secondaries=1` as `dnsclient`; Ze's prestart adds `10.99.0.1/24` to its eth0 beside the lab address | Serve two subnets of one shared network on one interface. The checker (`check_dhcp_shared_segment.go`) creates macvlan clients with fixed MACs on `dhcpclient`'s eth0 and binds each with dhcpcd: the client reserved in the household subnet binds 172.30.0.20 and the unreserved client binds from the household pool, each naming Ze's lab address as server identifier; the printer first leases from the household pool under a stray MAC, then takes its own MAC back and reboots its lease, and must log a DHCPNAK and bind its reservation 10.99.0.20 from server identifier 10.99.0.1. dhcpcd's `dhcp_start1` reboots from the saved lease of the interface name, and `read_lease` does not compare the lease's chaddr, which is what lets the stray lease be rebooted under the printer's MAC |
| `unbound.conf` | Unbound `unbound` (172.30.0.41), `test/interop/Dockerfile.unbound` | Put a real recursive resolver between Ze and Knot (`stub-zone` for `lab.example.`). `dns-resolver-forward-unbound` compares Ze's answer with Unbound's for an A RRset, a CNAME chain and a missing name; counts in Unbound's `log-queries` lines that Ze asked for `www` once across two client queries; requires the 30-record TXT RRset over TCP to equal Unbound's with Ze's `upstream-queries` `truncated` count at least one; and requires TC on Ze's own UDP reply to a 1232-octet buffer |
| `kea-dhcp6.conf` | Kea DHCPv6 server `kea-dhcp6` (IPv6 host 22 of the lab /64; the file's `fd00:1e:0::` selects an IPv6 lab network), `test/interop/Dockerfile.kea` | Serve Ze's DHCPv6 client from an implementation Ze did not write. The checker of `dhcpv6-client-renew-kea` reads Kea's INFO log, one exchange per distinct transaction id (`DHCP6_PACKET_RECEIVED`, `DHCP6_LEASE_ALLOC`, `DHCP6_LEASE_RENEW`, and `DHCP6_USING_SERVERID` at each start), and samples Ze's eth0 every 2 s: the leased /128 must be present with a finite `valid_lft` of at most the 40 s lease at every sample. Over three lease periods Kea must see one Solicit and one Request, between 10 and 16 RENEW exchanges that each extended the lease, and no Rebind: a client that never renews, renews without extending its deadlines (it loses the address after one lease and solicits again) or renews at every chance fails one of those bounds. The pool is one address (host `0x50`), so the lease is known before the run. The image deletes Kea's persisted server DUID on every start, while the memfile lease database stays in the container: the checker stops and starts Kea to change the server's identity under a live lease, so Ze's next RENEW names a server that no longer exists and only its REBIND is answered. Ze must hold the address for two lease periods after the stop, with no Solicit, and then renew with the restarted server. The image runs Kea on a copy of the mounted file (`/run/kea/kea-dhcp6.conf`, written at every start), because SIGHUP re-reads the file Kea started with. A scenario that also carries `kea-dhcp6-moved.conf` mounts it at `/etc/kea/kea-dhcp6-moved.conf`: the checker of `dhcpv6-client-confirm-kea` copies it over the live file and sends SIGHUP to move Kea to another subnet under a running lease (`DHCP6_DYNAMIC_RECONFIGURATION_SUCCESS` marks the reload). That scenario's lease is long (T1 300 s), so no Renew falls inside the run, and the `kea-dhcp6.packets` logger runs at debug level 55, where `DHCP6_RESPONSE_DATA` prints each Reply's status code option. Phase one sets Ze's eth0 down and up: Kea must log one CONFIRM after the bind and answer it `Success`, with no second Solicit, no Renew and no Rebind, and Ze must hold the /128 on every 2 s sample for 20 s. Phase two reloads Kea onto `fd00:1e:0:1::/64` and sets eth0 down and up again: Kea must answer the CONFIRM `NotOnLink`, then see one Solicit and one Request that leases `fd00:1e:0:1::50`, and within 60 s Ze's eth0 must hold that /128 and no longer hold the old address. A client that ignores the NotOnLink keeps the old address until T1, far past that bound. |
| `irr-server` | `le mock irr` (172.30.0.16) | Serve Ze's IRR queries. The file holds the mock's arguments, `--port` among them. The mock listens before Ze starts. A checker makes the server slow with `Lab.Pause` and unreachable with `Lab.Stop`. |
| `peeringdb-server` | `le mock peeringdb` (172.30.0.17) | Answer which AS-SET an AS registers. The file has the same form as `irr-server`. |
| `pmbmpd.conf` | pmacct `pmbmpd` (172.30.0.13:1790) | Read Ze's BMP stream with a collector Ze did not write. The file is also the selector: a scenario that carries it starts pmacct INSTEAD of Ze's own collector, because two collectors are two readings of one stream and only the third-party one is interop evidence. The typed checker greps pmacct's JSON msglog, so every needle is a field pmacct printed after decoding. |

The `ospf-te-frr` and `ospf-te-interas-frr` scenarios keep their FRR adjacency,
TED and flooded-LSA assertions and add a BGP-LS speaker sidecar. Ze exports its
native OSPF database through `bgp-ls-export`; the collector records actual
negotiated SAFI 71 UPDATEs, not injected substitutes. The checker reconstructs
the final received inventory, including withdrawals, with the native UPDATE
and BGP-LS decoders: the wire types and TLV codes come from the core codec
`internal/core/bgp/nlri/bgpls`, and the attribute decode runs through the
plugin's registered `bgp-nlri-ls` decoder. It requires exact Node and bidirectional Link auxiliary
IPv4 Router-ID TLVs for ordinary TE, and local IPv4 plus remote IPv4/IPv6 IDs
for the configured inter-AS link. It rejects missing, swapped, duplicate or
invented local IPv6 IDs. The bounded capture must finish successfully and
establish a BGP session; a historical matching UPDATE alone cannot pass.
<!-- source: internal/le/interoplab/bgp/check_ospf_bgpls.go -- checkOSPFRouterIDCollector, ospfBGPLSRouterIDVerdict, ospfBGPLSApplyUpdate -->

The inter-AS source assertion reads structured `show ospf database | limit type opaque-as`
output. It requires the configured remote AS and both ASBR IDs on one decoded
link, no Link ID, and a matching live Type-11, opaque-type-6 header. FRR's
AS-wide database must contain the same originator and LSA ID with matching
checksum and length. Neither a display label nor an address elsewhere in the
output proves that link. These source and flooding checks supplement, not
replace, the collector's final BGP-LS link and auxiliary Router-ID assertions.
<!-- source: internal/le/interoplab/bgp/check_ospf_interas.go -- checkOSPFInterASDatabase, ospfInterASSourceVerdict, ospfInterASFloodedVerdict -->

Both FRR fixtures explicitly configure `capability opaque`, separately from
TE origination, so their DDs can negotiate the opaque LSAs needed by this
proof. The native neighbor regression also keeps an O-clear peer: the
production summary filter must still establish Full without advertising
opaque headers to that peer. A capable interop fixture cannot replace that
negative control or excuse an ExStart/SeqNumberMismatch loop.
<!-- source: internal/plugins/ospf/neighbor/rfc5250_dd_capability_test.go -- TestDDNegotiatedOpaqueCapabilityControlsAdvertisedSummary -->
The capture deadline bounds reads as well as the outer loop. Expiry while
waiting for a new header is quiet completion; an unfinished header or body,
EOF, notification or send failure cannot certify a complete capture.
The same `--duration` deadline bounds the dial: while Ze refuses the connection
or is unreachable, the speaker redials every 250 ms, and when the deadline
passes it fails with the last dial error.
<!-- source: internal/le/interoplab/bgp/speaker.go -- runSpeakerSession, dialSpeakerPeer, readSpeakerMessage, readSpeakerExact -->
If either OSPF scenario fails, its checker captures both peers' interface and
neighbor detail, Ze's packet/drop and NSM counters, and FRR's DD packet debug
log before container teardown. The original Full-adjacency failure remains
the result; diagnostic query failures are retained alongside it.
<!-- source: internal/le/interoplab/bgp/check_ospf_bgpls.go -- ospfBGPLSFailureDiagnostics -->

The RFC 7606 mixed-UPDATE scenario first observes `198.51.100.0/24` in
FRR's BGP table and installed routing table. Only then does the checker send
the injector's explicit release route. The injector withdraws that seed and
announces `203.0.113.0/24` in one UPDATE, followed by a same-session fence
route. FRR must remove the seed and install the announcement and fence through
the injector's next hop. A byte-transparent relay independently checks the
split withdrawal and announcement through that fence, including exactly one
NEXT_HOP. FRR 10.7.1 discards a later duplicate attribute in `bgp_attr_parse`,
so FRR installation alone cannot prove that sender-side wire property.
<!-- source: internal/le/interoplab/bgp/check_mixed_discard.go -- checkMixedUpdateWire, requireMixedSplitWire -->

The typed-NLRI discard scenario requires the full requested speaker capture
on a valid OPEN and Established session. Its independent wire assertion
strictly decodes every reported UPDATE and requires exactly the injected
type-2 MAC/IP Advertisement: RD `172.30.0.9:1`, zero ESI and Ethernet tag,
MAC `00:11:22:33:44:55`, no IP address, and label 2. A different assigned
type, altered retained route, withdrawal, malformed envelope, early EOF or
missing OPEN cannot stand for successful discard of the unassigned type 99.
<!-- source: internal/le/interoplab/bgp/check_typed_discard_wire.go -- requireTypedEVPNWire -->

`no-family-peer-eor-frr` intentionally uses asymmetric OPENs: FRR advertises
IPv4-unicast Multiprotocol capability, while Ze, configured with no `family`
block, does not. The checker independently requires route arrival and that
capability DTO, then matches FRR's complete native receive payload for Ze's
exact address, IPv4 Unicast and VRF `default`. The default peer declaration is
FRR 10.7.1 at commit
[`f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1`](https://github.com/FRRouting/frr/tree/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1):
[`bgp_update_receive`](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgp_packet.c#L2602-L2622)
recognizes the empty non-MP UPDATE and
[`bgp_update_receive_eor`](https://github.com/FRRouting/frr/blob/f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1/bgpd/bgp_packet.c#L2330-L2338)
emits the message. A table entry is not an EOR substitute.

The scenario's `bgpd_options` enables file logging before integrated
configuration, so `frr_run`'s native startup precedes the initial receive
window. Only a decode after the sole startup is eligible, and that startup
must name release 10.7.1, bare or with FRR's build suffix after an underscore:
the lab image prints `bgpd 10.7.1_git starting: `. Another release, or a
longer one such as `10.7.10`, does not fence the log. The checker brackets
the log read with bgpd PID and `/proc` start ticks, log device/inode, exact
neighbor socket ports, Established state, one connection establishment and
zero drops. Foreign peers, address substrings, other families/VRFs, send
messages, pre-startup events and daemon/session/log replacement cannot certify
this observation. An identity query the wait's end cuts short, before or
after the log read, fails that probe and preserves the last complete
observation for the EOR wait's verdict; an observed identity replacement
still refuses immediately. The final Established check and identity
comparison retain the original-session survival assertion.
<!-- source: internal/le/interoplab/bgp/check_rfc.go -- checkNoFamilyEndOfRIB -->
<!-- source: internal/le/interoplab/bgp/check_rfc_predicate.go -- endOfRIBDecoded, frrStartupRelease, requireMultiprotocolAdvertisedOnly -->
<!-- source: internal/le/interoplab/bgp/check_no_family_eor.go -- readNoFamilyEORIdentity, probeNoFamilyEORIdentity, noFamilyFRRLogMessage -->
<!-- source: test/interop/scenarios/no-family-peer-eor-frr/daemons -- early bgpd logging -->

These are checker/source contracts, not a live result. Current native GREEN,
the actual Ze EOR-source cut producing RED despite route arrival, and restored
GREEN remain separately recorded runtime obligations. They do not recover or
replace missing historical originals.

A scenario that needs a test seam no shipped build carries holds a
`ze-le-daemon` file. Its presence is the declaration: the ze container then
starts `/usr/local/lib/ze-le/ze`, the daemon built with `ze_le`, under `tini`,
instead of the shipped `ze` every other scenario runs, so no other verdict
comes from a binary that differs from what ships. The checker's `ze` CLI
commands still run the shipped `ze`. The file cannot be combined with
`ze-reload.conf`, whose start runs the shipped `ze` through a shell, and the
preparation refuses a scenario holding both (`scenarioPeers`).
`bgp-panic-cease` is the one user: the ze_le reactor
(`session_panic_inject_le.go`) panics on the next UPDATE from a peer once
`/run/ze-inject/bgp-read-panic-<peer address>` exists, and removes the file
first, so one trigger raises one panic. The checker arms it for FRR and has FRR
redistribute a static route. It then requires that FRR's own neighbor JSON
records a RECEIVED Cease with subcode 0 (`lastResetDueTo`,
`lastNotificationReason`), that FRR counts two establishments and one drop,
and that ze still counts one establishment and no drop toward BIRD, which
still reports Established. In a shipped build `injectReadPanic` is an empty
function (`session_panic_inject.go`, `!ze_le`).
<!-- source: internal/le/interoplab/bgp/check_panic_cease.go -- checkPanicCease, frrReceivedCeaseUnspecific -->
<!-- source: internal/le/interoplab/bgp/check_rfc8212_default_reject.go -- checkRFC8212DefaultRejectFRR -->
<!-- source: internal/component/bgp/reactor/session_panic_inject_le.go -- injectReadPanic -->

`bgp-manual-eor-requested-frr` proves which End-of-RIB markers Ze sends a peer
configured `behavior { manual-eor true; }`, against FRR 10.7.1. Its external
process (`le test interop-bgp process bgp-manual-eor-requested-frr
manual-eor-requester`) acts from inside its handler for the peer-UP event,
which the initial sync waits for before it writes anything (`deliverPeerState`,
`internal/component/bgp/server/events.go`, and `Session.awaitInitialSyncStart`), and answers within 4 s, under the
engine's 5 s delivery timeout. On the first session it announces
`10.84.1.0/24` and asks for nothing: FRR must decode the route and, through a
10 s hold, no End-of-RIB. The checker then runs `clear bgp <ze>`. On the
second session the process announces `10.84.2.0/24` and asks for the IPv4
unicast End-of-RIB with the session's queueing gate still closed: in the part
of FRR's log written after the clear, FRR must decode the route and then
exactly one End-of-RIB, held for 10 s, and its table must hold the route.

The checker reads FRR's own receive log rather than `show bgp neighbor json`.
FRR's `bgp_update_receive_eor` (`bgpd/bgp_packet.c` at `frr-10.7.1`) logs
`rcvd End-of-RIB for IPv4 Unicast from <peer> in vrf default` at
informational level for every marker, before it tests
`PEER_STATUS_EOR_RECEIVED`, so a second marker is logged too. `bgp_update`
logs `<peer> rcvd <prefix>` under `debug bgp updates in`, and the order of the
lines is the order FRR handled one connection's UPDATEs. The
`gracefulRestartInfo.endOfRibRecv` flag is one bit, printed only for a peer
whose Graceful Restart capability FRR received, so it can show neither a
count nor an order, and the scenario negotiates no Graceful Restart.

It proves two things: an explicit request asked inside the sync is written,
after the route, and the sync writes no marker on a `manual-eor` peer. It does
not exercise a route-server replay's marker, because no replaying plugin is
attached.
<!-- source: internal/le/interoplab/bgp/check_manual_eor.go -- checkManualEORRequested, runManualEORProcess, requestManualEOR -->
<!-- source: internal/le/interoplab/bgp/check_manual_eor_predicate.go -- readManualEOR, requireNoManualEORMarker, requireOneManualEORMarkerAfterRoute, requireManualEORRequests -->

A scenario carrying `frr.conf` may also carry its own `daemons` file. That file
names which FRR daemons run and what each one is started with, so a scenario
needing a `bgpd` module (`-M bmp` for one that drives Ze's BMP receiver) carries
its own copy instead of adding the module to every scenario in the suite. Without
one, the shared `test/interop/daemons` is mounted.

It may also carry an `frr-image` file holding one image reference. Its FRR
containers then start from that release instead of the suite's FRR (and
`FRR_IMAGE` does not replace it), and the suite pulls each pinned release once.
A scenario needs this when the behavior under test exists only in a later FRR
than the suite's, or when the scenario must not follow an `FRR_IMAGE` override:
`bgp-linklocal-only-multihop-withdraw-frr` needs FRR 10.4.1 or later, the first
release here that negotiates the Link-Local Next Hop capability (77), because
without it a different gate withholds the route and the scenario cannot go red.
The five scenarios that carry one pin the same release as the suite,
`interoplab.FRRImage` (every lab peer runs its latest stable release), so a run with `FRR_IMAGE` naming an
older FRR still starts them from 10.7.1. A file naming no image, or two, is an
error.
<!-- source: internal/le/interoplab/bgp/prepare.go -- scenarioFRRImage, scenarioFRRReference -->
<!-- source: internal/le/interoplab/bgp/run.go -- pinnedFRRImages -->

A scenario may carry a `ze-sysctls` file: whitespace-separated `key=value`
assignments, each passed as `--sysctl` to Ze's container, so the runtime writes it
into the container's own network namespace before ze starts. Docker mounts
`/proc/sys` read-only, so a value ze would otherwise write itself is refused
there. `ospf-sr-anycast-nexthop-frr`, `ospf-sr-frr`, `ospf-ti-lfa-frr` and
`ospfv3-sr-labels-freertr` use it for `net.mpls.platform_labels`, which fib-kernel needs non-zero before it can
install a label route. `ospf-sr-frr` also sets `rp_filter` to 0 with it. Only `net.*`
keys are accepted; any other key, a token without `=` or an empty value refuses
the scenario before a container starts.
<!-- source: internal/le/interoplab/bgp/prepare_ze_sysctls.go -- zeSysctlArguments -->

`bgp-linklocal-only-multihop-withdraw-frr` exercises the off-connected-subnet
gate on one lab network: FRR's session address is on its loopback (10.255.0.3),
outside every subnet Ze is attached to, and the checker gives Ze a host route
via FRR's adjacent interface. There is no intervening router. This proves the
gate and FRR's received withdrawal, not a physically multihop path.
`test/plugin/linklocal-only-multihop-withdraw.ci` supplies the separate routed
IPv6-hop proof through a transit namespace. Ze's link scope reads the interface
table, not the configured BGP TTL.
<!-- source: internal/le/interoplab/bgp/check_linklocal_multihop.go -- checkLinkLocalOnlyMultihopWithdraw -->

`bgp-linklocal-only-multihop-receive-frr` exercises the receive half. The raw
injector is the multihop sender: its session address is on its loopback
(10.255.0.9), added before it listens, which needs `NET_ADMIN` for that container
alone, and the checker gives Ze a host route through the injector's lab address.
The injector replaces a Global next hop with `fe80::9` alone. Ze must drop the route
from its RIB and report it in `show doctor`, and FRR must lose the prefix. FRR's
session runs over IPv6 with `next-hop:self`, so no egress gate withholds the route
and FRR would keep it without the receive check. No router stands between Ze and the
injector: the scenario proves the verdict on the kernel's route, not a multihop path.
FRR announces nothing (`prefix-list ANNOUNCE-NONE out`). FRR 10.7.1's
`subgroup_announce_check` otherwise sends a selected route back to the peer it came
from, unless that neighbor is `solo`. Ze would relay the copy to the injector, whose
script takes KEEPALIVEs alone, and the injector's exit would withdraw the subject.
<!-- source: internal/le/interoplab/bgp/check_linklocal_multihop_receive.go -- checkLinkLocalOnlyMultihopReceive, prepareLinkLocalMultihopReceive -->

A scenario whose `ze.conf` runs the BMP sender (`bgp bmp sender`) and carries
no `pmbmpd.conf` starts `le test interop-bgp bmp-collector`. The lab reads that
from the parsed config, so a commented-out `bmp` block starts no collector, a
receiver-only `environment bmp` starts none either, and a `ze.conf` that cannot
be read or parsed fails the scenario's preparation, naming the file.

That collector listens on port 11019 and accepts one connection, so its
readiness probe lists the container's listeners with `ss -ltn` rather than
connecting: a probe connection would be the one session it takes. The lab
starts Ze only after that probe passes, so Ze's first dial is accepted rather
than refused into the sender's 30-second redial. After each message the
collector rewrites `/tmp/bmp-collector.json` as `{"types": [...]}`, one entry
per message in arrival order, each the RFC 7854 Section 4.1 name of its type
(`route-monitoring`, `statistics-report`, `peer-down`, `peer-up`,
`initiation`, `termination`, `route-mirroring`, or `type-<n>` for an undefined
one), plus `error` when the read ended on one. It stops reading once it holds
an Initiation, a Peer Up and a Route Monitoring, and exits 180 seconds after it
started. `bmp-frr` waits up to 120 seconds for the file to hold
`"initiation"`, `"peer-up"` and `"route-monitoring"`, quotes included, which
covers one refused dial and the delivery after it.
<!-- source: internal/le/interoplab/bgp/names.go -- bmpCollectorPort, bmpCollectorStatusPath, bmpCollectorRequired -->
<!-- source: internal/le/interoplab/bgp/helper.go -- runBMPCollector, writeBMPCollectorStatus, bmpMessageKind, bmpCollectorStatusNeedles -->
<!-- source: internal/le/interoplab/bgp/ze_ready.go -- listenerReadyProbe -->
<!-- source: internal/le/interoplab/bgp/check_extras.go -- scenarioExtras -->

Announcement and observer process plugins use
`le test interop-bgp process <scenario> <plugin>`.
These personalities are compiled into `le`; no interpreter or source mount
is present in the Ze image.

Ze runs each one as an external plugin, so a helper that serves a command the
checker types (`request interop paths-limit`, `request interop aigp-cost` and
`aigp-release`, `request interop srv6-release` and `show interop srv6-policy`,
`request interop atomic-release`) sends a `-cmd` module of its own at Stage 1.
Each command is the path of a `ze:command` node of that module, with a leaf
for each word the helper reads, as Stage 1 requires of every external plugin
([commands.md](../../../developers/plugins/commands/index.md), "Declaring and Handling
Commands"). A helper that declared a command with no node would be refused at
Stage 1, and ze would not start in the lab. `TestProcessHelperCommandsAreNodes`
and, under `ze_bgp`, `TestBGPProcessHelperCommandsAreNodes` judge each helper's
declaration as the conformance checker does.
<!-- source: internal/le/interoplab/bgp/helper_commands.go -- interopModuleImports, interopRequestText -->
<!-- source: internal/le/interoplab/bgp/check_paths_limit.go -- pathsLimitYANG, pathsLimitRegistration -->
<!-- source: internal/le/interoplab/bgp/helper_aigp_source_cost.go -- aigpYANG, aigpSourceCostRegistration -->
<!-- source: internal/le/interoplab/bgp/helper_srv6_identity.go -- srv6IdentityYANG, srv6IdentityRegistration -->
<!-- source: internal/le/interoplab/bgp/helper_atomic_policy.go -- atomicPolicyYANG, atomicPolicyRegistration -->
<!-- source: internal/le/interoplab/bgp/helper_commands_test.go -- TestProcessHelperCommandsAreNodes, requireHelperCommandsAreNodes -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- sidecar startup -->
<!-- source: internal/le/interoplab/bgp/ze_ready.go -- readZeConfig, zeSendsBMP -->
<!-- source: internal/le/interoplab/bgp/helper.go -- compiled process and BMP helpers -->
<!-- source: internal/le/interoplab/bgp/speaker.go -- compiled strict speaker -->
<!-- source: test/interop/scenarios/bgp-rfc7606-relay-shape-frr/ -- injector worked example -->
<!-- source: test/interop/scenarios/bgp-rfc7606-speaker-dup-attr/ -- speaker worked example -->
<!-- source: test/interop/scenarios/rtr-stayrtr/ -- StayRTR worked example -->
<!-- source: test/interop/scenarios/bmp-locrib-pmacct/ -- pmacct collector worked example -->

The pinned StayRTR v0.6.4 image runs with `-protocol 1 -enforce.version=true`.
Its default connection state advertises version 0 when rejecting Ze's initial
version-2 query. Enforcement sets the connection version to 1 before that
error, so Ze can reconnect at the advertised supported version.
`-refresh 10` is how often StayRTR re-reads its VRP file. The RTR timers it
sends Ze in End of Data are `-rtr.refresh 10` and `-rtr.retry 10` (StayRTR's
defaults are 3600 and 600 seconds), so Ze polls a cache every 10 seconds and
asks a failed cache again after 10.
Those 10 seconds apply only after a cache's first End of Data. Before it, RFC
8210 Section 6 has Ze retry a cache it never reached after the default Retry
Interval of 600 seconds, as BIRD and rtrlib do, so a first query that fails
costs that cache ten minutes, longer than any checker waits. Two lab defects
made that first query fail. The image patches the first: unpatched v0.6.4
refuses Ze's version-2 query by queueing its Error Report and cancelling the
connection at once, its send loop picks between the two at random, and Ze
sometimes reads a bare close ("read header: EOF") with no version to retry
at. The readiness probe (`stayRTRReadyCommand`) handles the second: StayRTR
answers `/rpki.json` with status 200 and `"roas":null` before it reads its VRP
file and binds the RTR port, so the probe also requires a prefix in the export
and an open RTR port.
<!-- source: internal/le/interoplab/bgp/prepare.go -- stayRTRReadyCommand -->
The `rtr-stayrtr` checker then requires two IPv4 and two IPv6 VRPs and checks
the per-prefix validation answers. HTTP readiness alone proves no RTR transfer.
A changed cache command requires an image rebuild; `NO_BUILD=1` retains the
old image. For a current result, rebuild the image and run
`INTEROP_SCENARIO=rtr-stayrtr ./le test integration interop`. Read that run's VRP
and validation checks; an archived result does not establish the current outcome.
<!-- source: test/interop/Dockerfile.stayrtr -- pinned protocol and enforcement flags -->
<!-- source: internal/le/interoplab/bgp/check_rpki_reload.go -- StayRTR VRP, validation, and reload assertions -->

### Live RPKI policy reload

The `rtr-stayrtr` scenario also runs FRR as a source and BIRD as an export sink.
It changes Invalid policy from reject to accept, then restores reject through
SIGHUP. Each reload must advance the applied configuration generation once.
The same Invalid route must change eligibility, selection, and BIRD export
without a source UPDATE or route refresh. A Valid control route remains usable.
All phases require the same complete four-VRP set from StayRTR.

Continuity uses FRR's `connectionsEstablished` counter while its peer is
Established, plus Ze's connection, OPEN, UPDATE, and refresh counters.
The FRR counter identifies a session within the configured peer object's
lifetime, not across daemon restart or peer recreation. The checker does not
use FRR's derived wall-clock epoch, which can change without a reconnect.
BIRD's session identity, TCP endpoints, and Ze-side lifetime counters must also
remain unchanged. RTR reconnection is permitted; route reannouncement is not.
This carrier does not test disabling validation or rejecting a reload transaction.
<!-- source: internal/le/interoplab/bgp/check_rpki_reload.go -- checkRPKIPolicyReload -->
<!-- source: internal/le/interoplab/bgp/check_rfc.go -- queryFRRSessionGeneration, waitFRRNewSession -->

### RTR cache preference, failover and fail-back

The `rtr-stayrtr-preference` scenario gives Ze two StayRTR caches serving
different VRP sets: the preferred cache at 172.30.0.12 (preference 10, from
`vrps.json`) and a standby at 172.30.0.14 (preference 20, from
`vrps-standby.json`). `ze.conf` lists the standby first, so a client that used
the configuration order instead of the preference would sync the standby. FRR
announces 9.59.0.0/24 and 10.59.0.0/16 from AS 65001, and Invalid routes are
rejected: 9.59.0.0/24 is Valid only under the preferred set, and the standby
set makes it Invalid. 10.59.0.0/16 is Valid under both and is the control.

The checker waits through three phases, each bounded at 90 seconds: the
preferred cache in use, then the standby in use after it stops the preferred
container, then the preferred cache again after it starts it. A phase holds
when `show bgp rpki | status` lists both caches with exactly one synced, the
expected one; when `show bgp rpki | roas` equals exactly that cache's set, so a
union of both sets fails; and when BIRD holds 10.59.0.0/16 with path
`65000 65001` and holds 9.59.0.0/24 under the preferred cache, or does not
hold it under the standby. The predicate's accepted and refused shapes are
unit-tested in `TestRPKIPreferencePhaseError`.

Results on 2026-10-27, `INTEROP_SCENARIO=rtr-stayrtr-preference ./le test
integration interop`, each break built with `GOFLAGS=-overlay` and the image
rebuilt by the harness:

| Build | Result |
|-------|--------|
| unmodified, before the StayRTR patch and readiness probe | 3 passes, 2 failures in phase 1. Cause: StayRTR v0.6.4 sometimes dropped the Error Report that refuses Ze's version 2 query, so Ze read a bare close and waited the default 600-second Retry Interval, and the readiness probe answered before StayRTR served RTR (the StayRTR paragraph above) |
| unmodified, with the patched StayRTR image | 10 passes in 10 runs, two loops in parallel |
| the preference sort reversed in `startSessions` | red in phase 1: "show bgp rpki status names 172.30.0.14 as the cache in use, want 172.30.0.12". Rerun with the patched image: the same red, and Ze's log holds no transport error ("read header: EOF") and no refusal, so the red is the sort's |
| the preference sort made a no-op, before the config-order fix | pass, because the cache list then came from ranging over the config's `cache-server` map, in random order. `parseRPKIConfig` now reads the operator's order, so the no-op break would follow `ze.conf`, which lists the standby first |
| `cacheGroup.load` refusing any cache more preferred than the holder (never fails back) | phases 1 and 2 pass, red in phase 3: "fail-back to the preferred cache ... names 172.30.0.14 as the cache in use, want 172.30.0.12" |
<!-- source: internal/le/interoplab/bgp/check_rpki_preference.go -- checkRPKICachePreference, waitRPKIPreferencePhase, rpkiPreferencePhaseError -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- stayrtr-standby container when the scenario carries vrps-standby.json -->
<!-- source: test/interop/scenarios/rtr-stayrtr-preference/ -- preference worked example -->

### Live BFD profile edit

The `bgp-bfd-profile-edit-live-frr` scenario is the `bfd-frr` lab plus a
reload. Ze's BGP peer opts into BFD under profile `fast` at 300ms and detect
multiplier 3; `ze-reload.conf` edits that profile to 200ms and multiplier 5 and
changes nothing else. Once FRR's BFD session is up at 300ms, the checker reloads
Ze through SIGHUP (`applyZeReload`, the same reload `rtr-stayrtr` drives) while
that session is Up. FRR must then report `remote-transmit-interval` 200,
`remote-receive-interval` 200 and `remote-detect-multiplier` 5 in
`show bfd peer <ze> json`, which it reads from Ze's packets. RFC 5880 Section
6.8.3 makes that change a Poll Sequence on an Up session.

Continuity compares four values read before and after the reload. Both BFD
discriminators (`id`, and `remote-id`, Ze's discriminator) must stay the same,
so the session was not rebuilt. The `session-down` counter of
`show bfd peer <ze> counters json` must not move, so no flap went unseen
between two samples. FRR's BGP `connectionsEstablished` must not move either.
FRR's own intervals stay at the bfdd defaults throughout, so the remote fields
are the only ones the reload can change.
<!-- source: internal/le/interoplab/bgp/check_bfd_profile_edit.go -- checkBFDProfileEditLive, requireBFDProfileEditContinuity -->
<!-- source: test/interop/scenarios/bgp-bfd-profile-edit-live-frr/ -- ze.conf, ze-reload.conf, frr.conf -->

### BFD AdminDown and BGP strict mode

Two scenarios give Ze a strict BGP peer whose BFD session one end holds in
AdminDown. The peer is the lab's own speaker, which advertises capability 74 and
answers BFD itself. Both are written and not yet run, so neither is evidence yet.

| Scenario | What happens | What a pass needs |
|----------|--------------|-------------------|
| `bgp-bfd-strict-admindown-speaker` | The speaker is silent on BFD for 15 seconds and then sends only AdminDown (RFC 5882 Section 4.1) | Ze's OPEN arrives before the silence ends, and its first KEEPALIVE after the first AdminDown that was really sent. `show bgp peer` on Ze says Established. BFD never comes Up on the speaker, and the connection lasts to the end of the run |
| `bgp-bfd-shutdown-lifted-speaker` | Ze starts with `shutdown true` on the pinned session it shares with the peer, and a reload removes it (RFC 5882 Section 3.3) | BGP is Established. `show bfd` then holds `"state": "admin-down"` and `"refcount": 2` before the reload, and `"state": "up"` after it. The one BGP connection lasts to the end of the run |
<!-- source: internal/le/interoplab/bgp/speaker_bfd_admin_down.go -- judgeBFDAdminDown -->
<!-- source: internal/le/interoplab/bgp/checkers.go -- scenarioOperations -->
<!-- source: test/interop/scenarios/bgp-bfd-strict-admindown-speaker/ -- ze.conf, speaker-args -->
<!-- source: test/interop/scenarios/bgp-bfd-shutdown-lifted-speaker/ -- ze.conf, ze-reload.conf, speaker-args -->

### BFD over link-local

`bfd-link-local-frr` runs no client protocol. Ze's `bfd` root pins one
single-hop session to FRR's link-local on `eth0`, with Ze's own link-local as
the source; FRR's `bfd` block names
`peer <Ze's link-local> local-address <FRR's link-local> interface eth0`.
Without `local-address`, bfdd 10.3.1 sources its packets from `eth0`'s global
address, so neither side matches the other's packets to its session and FRR
stays down with `remote-id` 0.
Both files carry both placeholders, so both containers own their address
before the daemons start. The checker waits for FRR's
`show bfd peer <Ze's link-local> interface eth0 json` to read `up`, then for
Ze's `show bfd` to hold an `up` session to FRR's address on `eth0`,
and requires the discriminators to have crossed: FRR's `remote-id` equals Ze's
`local-discriminator`, and Ze's `remote-discriminator` equals FRR's `id`.
Each value exists only on the side that chose it until a packet carries it
over, so neither clause holds on one direction of traffic.

The scenario is acceptance evidence. RFC 5881 Section 3 makes both sides
Active, so once FRR answers, the session also converges through Your
Discriminator, and the zone Ze reconciles on a first packet is not what the
scenario can tell apart. The send side cannot fail here either: every session
of the loop names `eth0`, so the loop's socket is bound to that device
(`resolveLoopDevices`) and the kernel puts the packet on `eth0` with no zone
and no ifindex. Both reverts still passed the harness run on the Linux host
(2026-10-20). The discrimination is
`test/bfd/bfd-first-packet-link-local.ci` in the QEMU guest, and
`bfd-link-local-two-links-frr` against FRR.

`bfd-link-local-two-links-frr` puts two links between Ze and FRR and ONE
address pair on both. Each container's prestart builds `eth1` (VLAN 101) and
`eth2` (VLAN 102) over `eth0`, and gives the container's link-local to both, so
the address cannot tell the two sessions apart and only the link can. Ze names
one session per link; FRR one peer per link. Two things make it discriminate:

- **Send.** The sessions name two interfaces, so the loop's socket is bound to
  no device, and a packet reaches its link only through the zone `sendZone`
  puts on the destination or the ifindex `pinsToLink` asks for. Without either,
  the kernel refuses the write (`sendmsg: invalid argument`) and FRR hears
  nothing.
- **Receive.** Ze's prestart installs an nft output rule in table
  `inet bfdfirst` that drops every BFD Control packet Ze sends with Your
  Discriminator zero. FRR then learns Ze's discriminator only from a packet Ze
  sends after selecting FRR's first packet by address and link, so without the
  zone reconciliation (`reconcileZone`) neither side leaves Down. Ze logs each
  dropped send as `bfd send failed ... operation not permitted`, which is the
  rule working.

The checker reads the links from Ze's own `show bfd` (the interfaces of
its sessions to FRR's link-local, at least two), then runs the one-link check
on each: FRR's peer on that link Up, Ze's session on that link Up, and the
discriminators crossed. On the Linux host (2026-10-20) the harness run passed
with the code as it is and failed at assertion 2, FRR's peer on `eth1` still
`down` with `remote-id` 0, under each break: `reconcileZone` returning its key
unchanged, and `sendZone` returning `""` with `pinsToLink` returning false
(Ze then logs `sendmsg: invalid argument` for every send).
<!-- source: internal/le/interoplab/bgp/check_bfd_link_local.go -- checkBFDLinkLocal, checkBFDLinkLocalTwoLinks, checkBFDLinkLocalOn, zeLinkLocalLinks, zeLinkLocalSession, requireCrossedDiscriminators -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- scenarioPrestarts, renderPrestarts, linkLocalPrestart -->
<!-- source: test/interop/scenarios/bfd-link-local-frr/ -- ze.conf, frr.conf -->
<!-- source: test/interop/scenarios/bfd-link-local-two-links-frr/ -- ze.conf, frr.conf -->
<!-- source: internal/le/interoplab/bgp/prepare_bfd_link_local.go -- bfdLinkLocalTwoLinksZePrestart, bfdLinkLocalTwoLinksFRRPrestart -->

### Plugin capability replacement by reload

`bgp-role-reload-frr` and `bgp-role-reload-frr-forked` keep FRR configured as
Customer in non-strict mode. Ze starts without a Role, adds Provider through
SIGHUP, then removes it through a second SIGHUP. Each reload must advance
`show system reload | status` by one applied generation. FRR must report a new
established-session generation and the received `remoteRole` at each step:
`undefined`, `provider`, then `undefined`. The two scenarios use the same
checker over the internal plugin and real TLS connect-back transports.
<!-- source: internal/le/interoplab/bgp/check_role_reload.go -- checkRoleReload -->
<!-- source: internal/le/interoplab/bgp/register_role_reload.go -- init -->

FRR 10.7.1's `bgp_role_violation` accepts an absent Role in non-strict mode
and a Customer/Provider pair. Its `bgp_show_peer` writes `remoteRole` from the
Role received in OPEN; `bgp_get_name_by_role` supplies the names above. The
checker reads those foreign observations after the applied-generation barrier,
so a reload that leaves the startup declaration in place cannot pass.
<!-- source: internal/le/interoplab/bgp/check_role_reload.go -- checkRoleReload -->

### Live attach and BFD opt-in without a session reset

Three scenarios change a running FRR peer's Ze config by SIGHUP and require
FRR's BGP `connectionsEstablished` to stay where it was before the first reload,
through every reload except the BFD opt-in removal.

| Scenario | Reloads | What FRR must show |
|----------|---------|--------------------|
| `bgp-attach-receive-only-live-frr` | `ze-reload.conf` attaches `adj-rib-in` to the peer, receive-only | exactly one more `messageStats.routeRefreshRecv` (one negotiated family, RFC 2918 Section 4), and Ze's `show rib bgp \| adj-rib-in` then holds the route FRR announced before the reload |
| `bgp-bfd-enable-live-frr` | `ze-reload.conf` adds the peer's non-strict BFD opt-in, `ze-reload-edit.conf` edits its profile to 200ms and multiplier 5, `ze.conf` removes the opt-in | BFD Up at 300ms after the add; the same discriminators and no `session-down` at 200ms after the edit; BFD Down with `remote-diagnostic` `administratively down` after the removal |
| `bgp-bfd-dynamic-enable-live-frr` | `ze-reload.conf` adds the opt-in to the template of the group FRR joins as a dynamic peer, `ze.conf` removes it | BFD Up at 300ms after the add, Down with `remote-diagnostic` `administratively down` after the removal |

The attach checker first requires that `adj-rib-in` holds nothing for FRR, so
the route it finds afterwards can only have come from the catch-up refresh.
The BFD configs keep the `bfd` root in every step, because an opt-in names a
profile of the bfd plugin.

The removal step asserts what Ze sends and stops there. Ze releases the BFD
session with AdminDown, diagnostic 7 (RFC 5880 Section 6.8.16), and FRR 10.3.1
then resets BGP with Cease/BFD Down, although RFC 5882 Section 4.2 says
"clients SHOULD NOT take any control protocol action" on a remote AdminDown.
That reset is a recorded peer deviation, not a Ze failure, so the checker does
not require BGP to survive the removal.

A scenario that reloads more than once names each further config
`ze-reload-<step>.conf`. The harness mounts every such file in the ze container
at `/etc/ze/<file name>`, beside `ze-reload.conf` at `/etc/ze/reload.conf`, and
`ze.conf` stays at `/etc/ze/bgp.conf`, so a checker reloads back to the start
with `applyZeReload` on that path.
<!-- source: internal/le/interoplab/bgp/check_live_keep_session.go -- checkAttachReceiveOnlyLive, checkBFDEnableLive, checkBFDDynamicEnableLive, requireOneRefreshSameSession, removeAndSignalAdminDown -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- scenarioPeers -->
<!-- source: internal/le/interoplab/bgp/names.go -- zeStepReloadConfigPattern, zeMountedStepReloadConfig -->

### RPKI route retention

`INTEROP_SCENARIO=rpki-frr ./le test integration interop` runs FRR as the BGP
source for `9.43.0.0/24`, `10.43.0.0/24`, and `11.43.0.0/24`. The checker
requires an established session and all source routes in FRR. Ze must retain
all received routes in Adj-RIB-In: Valid (`1`) and NotFound (`2`) are eligible;
Invalid (`3`) has `ineligible: true`. Missing routes or missing eligibility
fields fail the observation. The process observer and native checker use the
same structural predicate and save the observed route objects in
`/tmp/rpki-check.json` inside the Ze container.

This scenario exercises FRR-to-Ze BGP reception with RPKI eligibility decisions.
It uses the same-repository `le mock rpki` RTR cache mock and does not establish
independent RTR interoperability. The `rtr-stayrtr` scenario uses StayRTR for
that purpose. The retention observation does not measure downstream export:
FRR originates these routes, and there is no separate receiving peer.
<!-- source: internal/le/interoplab/bgp/helper.go -- requireRPKIObservation, requireRPKIResult -->
<!-- source: internal/le/interoplab/bgp/check_extras.go -- scenarioRPKIFRR -->

The functional `rpki-revalidate-late-sync` carrier uses an observer-controlled
RTR barrier. The mock waits for `rpki-sync.release` in the test's private working
directory. Only after the observer reads a retained, eligible NotFound route and
an empty VRP set does it create that file. The observer then requires the same
received attribute, next-hop, and NLRI bytes with Invalid/ineligible state.
Scheduling delays cannot let the cache synchronize before the initial observation.
<!-- source: internal/test/mock/rtr/rtr.go -- rtrMockWaitRelease -->
<!-- source: internal/test/fixture/plugin_fixture_15_rpki.go -- plugin15RPKILateSync -->

The same private-directory barrier controls the RR and RS
`bgp-{rr,rs}-rpki-pending-withdraw-relay` and
`bgp-{rr,rs}-rpki-revalidate-relay` functional carriers. Each has its own wire
expectation: pending-withdraw cases permit only the revalidated fence route;
revalidation cases require the route on the destination's second connection,
after its End of RIB. The RR expectation includes reflection attributes and the
RS expectation has its own AS path. A successful RTR transfer alone proves none
of these downstream outcomes. Each carrier needs its own live run and a
discriminating route-behavior break, separately from the shared cwd break.
<!-- source: internal/test/fixture/plugin_fixture_15_rpki.go -- plugin15RPKIPendingWithdrawRelay, plugin15RPKIRevalidateRelay -->

### Prove a scenario discriminates

An interop scenario is evidence only if it goes RED when the behaviour it tests is
broken. Before you rely on a new scenario, revert the fix, run the scenario, and
confirm that it fails. Then restore the fix and confirm that it passes.

**Let the harness build. Do NOT `docker build -t ze-interop` by hand and then run
with `NO_BUILD=1`.** A tag is shared by every run on the host. A build in another
session rebinds that tag between yours and your container start. Your mutation run
then measures a daemon you did not build, and that inverted a proof twice in one
review on 2026-08-05. Quiet `Docker.Build` calls read the image ID from
`docker build -q`. A caller supplying `ImageBuild.Progress` streams Docker's
stdout and stderr, then obtains the immutable ID by inspecting its unique
run-owned tag, never the shared cache tag. The suite pins every container of
the run to that immutable ID. Quote that ID beside the result, because it
names the binary the run measured.

The suite prints `interop: image <name>: reference <ID>` after each successful
local build, before a peer starts. The default progress stream keeps that ID
beside the scenario verdict in native job logs. Pulled images and `NO_BUILD=1`
do not print this build identity.
<!-- source: internal/le/interoplab/lab.go -- prepareImages -->

The GoBGP export-reload successor also records the actual image ID of each
registered live peer container before reading versions or configuration. Its
`proof.json` carries `image-<peer>` identities, including pulled peers whose
suite build result still names a tag. `CheckerLab.PeerImage`, which the real
`Lab` answers, inspects that container's
consumed image and refuses missing or malformed IDs; it never substitutes the
current shared tag. This records the current run's provenance and does not
recover an earlier run's missing image identity.
The same identification step requires the applied patch bytes inside that image
to equal this checkout's patch, and validates its named SHA256 before reading
configuration files. Neither an old image nor a version string supplies the
patched producer's identity.
<!-- source: internal/le/interoplab/peer_image.go -- Lab.PeerImage -->
<!-- source: internal/le/interoplab/bgp/check_gobgp_reload_patch.go -- gobgpReloadProof.identifyPatch -->
<!-- source: internal/le/interoplab/bgp/check_gobgp_reload.go -- gobgpReloadProof.identify -->

A scenario that passes either way (common when the peer must accept both the old
and the new wire form) proves acceptance, not correctness. Say which one it
proves in the spec's Goal Validation, and move the discrimination to a unit or
mutation test that CAN fail.

A scenario added to ALREADY-WORKING code never had a red phase, so its
discrimination is unproven until you force one. That is not TDD's red-then-green:
a regression test and a scenario for existing behaviour both start green.

Seven traps make a scenario pass whatever the code does. Check each by its tell
before you call the scenario evidence:

| Vacuity trap | Why it passes anyway | The tell |
|--------------|----------------------|----------|
| A scenario for a sender-side wire change whose receiver is obliged to accept any form (RFC 7606 Section 5.1: receivers accept any field combination) | A conforming peer accepts the old and the new wire equally | Reverting the sender change leaves the peer's routing table identical |
| A test asserting the ABSENCE of something (no log line, no allocation, no route) | Deleting the mechanism leaves the same absence | Ask what would still be absent if the code were removed |
| A test whose fixture is at an extreme (all fields set, maximum value) | An off-by-one or a partial break still handles the extreme | Boundary the fixture: test one below and one above |
| A test whose data reaches the peer by a DIFFERENT path than the one changed | The unchanged path still delivers | Trace which code path actually produces the asserted bytes. A scenario proving two peers are NOT merged is this trap when they are already kept apart by another fact: `local-as-replace-as-partition` passed with the group key's prepend zeroed until BIRD was made to advertise the RFC 8654 capability FRR advertises by default, because the two sessions differed in `announceFacts.extended`. Log each peer's key in the red build |
| An assertion whose clauses are all satisfied by ONE stimulus | Each clause reads as an independent observation, and they are one observation written twice | Name the single event that satisfies every clause. Then ask which clause a peer that did nothing would still satisfy |
| A counterfactual that fails at a step BEFORE the assertion it is meant to prove | The run is red, so the proof looks discriminating, yet the assertion under test never ran | Read which step the red run names. The Compose proof's `break-volume` failed at import, so its second-login checks had never been seen red until `break-commit` failed at second-login (`internal/le/test/deployment/compose.go`) |
| A concurrency test whose operations never contend: each goroutine finishes before the next one starts, or they touch disjoint state | A race, a lost update or an ordering defect needs two operations inside one critical window, and a serialized run never opens it | Make the overlap observable: both operations reach a barrier before either proceeds, or the test counts the operations that were in flight at once and asserts that count is above one. Remove the lock or the ordering the test is about: a test that stays green never contended |
<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiate (ExtendedMessageSend follows the peer's advertisement) -->
<!-- source: test/interop/scenarios/local-as-replace-as-partition/bird.conf -- enable extended messages -->

The fifth trap is what the IPsec suite carried until 2026-09-04, and it is worth
reading in full because the shape recurs. `verifyTunnelTraffic`
(`internal/le/interoplab/ipsec/helpers.go`) pinged from Ze to strongSwan and
passed when each peer's ESP byte counters advanced. Both clauses were satisfied by
that ONE ping: Ze encrypting the echo request advances Ze's outbound SA, and
strongSwan decrypting the same request advances strongSwan's inbound SA. Nothing
required strongSwan to have encrypted anything toward Ze.

RFC 4301 Section 4.1 says why the aggregate could not discriminate:

> An SA is a simplex "connection" that affords security services to the traffic
> carried by it.

A protected bidirectional flow is two SAs, and the RECEIVER chooses the SPI, so
both peers name one direction by the same SPI value. Measured in
`psk-site-to-site`: Ze holds `src 172.28.0.2 dst 172.28.0.3 spi 0xc12fa7e3` and
`src 172.28.0.3 dst 172.28.0.2 spi 0xf008af63`, and strongSwan holds those same
two SPIs. A counter map keyed by SPI alone therefore folds the two peers' views of
one direction into one entry. `verifyESPDirections` now reads each simplex SA by
its own `src`/`dst` header and takes the set of directions its caller can claim,
and it also refuses a ping whose `% packet loss` summary is missing or non-zero.
<!-- source: internal/le/interoplab/ipsec/helpers.go -- directed ESP counters and the lossless-ping clause -->

### Which layer proves what

Each layer answers one question, and a question goes to the cheapest layer
that can decide it.

| Layer | What it proves | Where |
|-------|----------------|-------|
| Producer unit test | Ze's product behaviour: the encoder, the FSM, the filter that makes the bytes | The producing package's `_test.go` |
| Replay of a recording | The checker's logic: what it concludes from the answers a real lab run gave it | `interoplab.ReplayScenario`, from a test in the lab's package |
| One lab pass per scenario | The whole path end to end, against the real peer daemon | `./le test integration <lab>` |
| Start probe | A staged helper starts and answers ("The start probe" above) | The lab's preflight |

A lab pass that is red, and a checker change meant to turn it green, are not
judged by rerunning the lab until it passes. Record the run, then judge the
checker over the recording. A change to a checker whose scenario has a
committed recording carries a replay test over it
(`ai/rules/points/testing/directives/draft-a-ci-before-it-goes-live.md`).
Replay never replaces the lab pass for product behaviour: a scenario still owes
one green lab run end to end.

### Recording and replaying a checker

`Suite.Run` hands every checker a recorder in front of the real `Lab`. The
recorder forwards each `CheckerLab` call and writes it, in call order, as one
JSON line to `<session scratch>/interop-recordings/<lab>/<scenario>-<run id>.jsonl`.
The first line is a header: the format version, the lab, the scenario, and the
network, links and memberships the `CheckContext` carried. Each call line holds
the method, the peer, the argv, the NAMES of the environment variables the
checker passed (never their values), the answer, the error text with its typed
kind, and the exit code. The last line is the lab's verdict. The lab is the
registered catalog whose scenario root holds the scenario, and the run id is
the Docker client's.

The recorder and the replay lab implement `CheckerLab` and nothing more, so
every lab capability a checker uses is a `CheckerLab` method, `PeerImage`
included (recorded as `peer-image`, the image ID as its answer). A checker
never type-asserts its `Lab` for a method outside that interface: the recorder
in front of the real `Lab` does not carry it, and the checker would lose the
capability in every lab run.

Each answer field is bounded at 1 MiB (`recordingAnswerOctetsMax`). A longer
answer keeps its first MiB and is marked `truncated`, and an answer that is not
UTF-8 text is marked `not-text`, because JSON cannot carry its octets unchanged.

A full run, with no selector, keeps only the failed scenarios' recordings. A
run that selects fewer scenarios than its catalog holds keeps every one. A
failed scenario names its recording in its diagnostics
(`interop: <scenario>: checker recording: <path>`), and a kept passing
recording is named on the progress stream. A run that cannot resolve a
recording directory (no checkout, no session, no registered catalog) still
runs, and says once `interop: checker recordings are off: <reason>`.

`interoplab.ReplayScenario(ctx, checkout, path)` opens a recording, finds the
scenario's checker through its lab's registered catalog, and runs the checker
against a lab that answers each call from the recording, in order, matched on
the method, the peer, the argv, the environment names and the call's own
parameter. It answers the lab's verdict beside the replayed one. It refuses,
with a `*ReplayRefusal` naming the expected and the actual call, a call the
recording does not hold at that position, a call past its end, a truncated or
`not-text` answer, a recording of another version or with no verdict line, and
a checker that returns before the recording's last call. The refusal says the
checker must be judged by a lab run, and names the command that runs the
scenario. A replay never guesses an answer, so a checker never passes on data
the lab did not produce.

What replay can and cannot reproduce:

- A checker that reaches the lab only through `CheckerLab` replays whole. The
  BGP relay checkers read their capture through `CheckerLab.Query`, so the
  recording already holds the bytes they judged. A checker that reads a file
  from its scenario directory or the checkout reads it again from the checkout.
- A poll (`interoplab.Wait`) that ended on a ready answer replays the same
  probes in the same order, and each unready probe still waits its real
  interval. A poll that ended on its deadline made as many probes as its
  timeout allowed in the lab; replay answers at once, may start one more, and
  then refuses that call, or, when the checker's next call has the same argv,
  answers it with that call's answer. Judge a checker whose recording ends in a
  timed-out poll by a lab run.
- Calls a checker makes from several goroutines are recorded in the order they
  finished, and a replay that issues them in another order refuses.

To commit a recording as a fixture, copy it from the session scratch into
`internal/le/interoplab/<lab>/testdata/<scenario>/`, and review it before the
commit like any fixture: it carries environment names only, but an answer can
still print a secret, and such a recording is never committed. The BGP lab's
`TestLocalPrefStripReplaysTheLabRecording` replays the recording of
`bgp-local-pref-strip-gobgp`, and `TestLDPBackoffClearReplaysTheLabRecording`
that of `ldp-backoff-clear-frr`. `TestCheckersPassOnARenumberedLab` replays runs
taken on `172.30.1.0/24`, kept in `testdata/any-network/<scenario>/`.
<!-- source: internal/le/interoplab/record.go -- checkerRecorder, recordingPlan, recordChecker, recordingAnswerOctetsMax -->
<!-- source: internal/le/interoplab/replay.go -- ReplayScenario, ReplayRefusal, replayLab -->
<!-- source: internal/le/interoplab/lab.go -- CheckerLab, Suite.Recordings, Suite.runScenario -->

### IPsec diagnostic environment

The IPsec lab sets `ZE_LOG=debug`, the registered base logger key `ze.log`, on
its Ze container. `ZE_LOG_LEVEL` names no effective base level and cannot
enable the diagnostic records a checker observes. Scenario `ze-env` files
remain additive: a more specific key such as `ZE_LOG_IKE=info` selects that
subsystem's level without changing the shared default.
<!-- source: internal/le/interoplab/ipsec/ipsec.go -- zeEnvironment, prepareScenario -->
<!-- source: internal/core/slogutil/slogutil.go -- getLogEnv, Logger -->

### IPsec injected datagrams

`out-of-sa-request-notified-over-sa` proves RFC 7296 Section 2.21.4 against
strongSwan. Once the PSK tunnel is up, strongSwan sends Ze, from its own
address and port 4500, a header-only IKE datagram whose SPI pair names no IKE SA.
`rawprobe -p udp -s 4500 -d 4500 -x <hex> -B` (`test/interop-ipsec/rawprobe.c`) writes it through a raw IP
socket with a per-socket outbound `IP_XFRM_POLICY` bypass (`XFRM_POLICY_OUT`,
`XFRM_POLICY_ALLOW`, zero selector and no templates), so the datagram leaves
strongSwan in the clear outside the `0.0.0.0/0` tunnel-mode Child SA just as a
real out-of-SA IKE packet on UDP 4500 does, while `craftedProbe` omits `-B` so
its inner-checksum probes traverse ESP.
charon logs a `parsed INFORMATIONAL request` line only for a message it
decrypted under an IKE SA, so a line carrying `N(INVAL_IKE_SPI)` shows that Ze's
notice arrived protected over the existing SA. A copy marked as a response goes
first and must draw no such line within five seconds, and the SA and its tunnel
must survive both.

<!-- source: internal/le/interoplab/ipsec/suspicious.go -- checkOutOfSARequestNotifiedOverSA, injectOutOfSA, countProtectedInvalidIKESPI -->

`ipsec-auth-corrupt-response-strongswan` proves RFC 7296 Section 2.4 with Ze as
the initiator: forged IKE_AUTH responses that fail their integrity check do not
end Ze's handshake. After a control establishment, strongSwan holds its own
IKE_AUTH responses to Ze in an nftables table on its output hook, matching
UDP source port 4500 and the Exchange Type octet (`@th,240,8`, 35). It then
terminates the IKE SA, and Ze reconnects. Ze sends IKE_AUTH from port 4500
because it offers MOBIKE (`mobikeAuthOffer`), and charon answers along the path
the request came in (`build_response`), so IKE_SA_INIT still passes on port 500.
charon logs `received retransmit of request with ID 1, retransmitting response`
for each retransmission Ze sends into the hold (`process_message` and
`is_retransmit` in `task_manager_v2.c`, strongSwan 6.1.0). The checker then
injects twenty IKE_AUTH responses under the live SPI pair, at Message ID 1, each
with an Encrypted payload of filler. rawprobe's raw socket passes the same output
hook as charon's socket, so the hold rule exempts the forgeries' UDP length.
That socket also takes the XFRM output path, and charon has already installed
its Child SA (selectors `0.0.0.0/0`) when it answers into the hold, so without
help the forgeries would leave as ESP under an SA Ze never installed and die in
Ze's kernel (`XfrmInNoStates`). The checker adds an outbound XFRM policy with
no template on strongSwan, for UDP toward Ze at priority 1, and removes it once
the counter has risen and before the hold lifts. The selector names no port:
rawprobe opens its raw socket without `IP_HDRINCL`, and `raw_sendmsg`
(`net/ipv4/raw.c`) looks the flow up with the socket's protocol and both ports
zero, so a selector on port 4500 never matches it. A failing run of this
checker carries strongSwan's XFRM tables and nftables counters, Ze's XFRM and
UDP counters, sockets and `ze_ipsec` series, and rawprobe's own report.
`ze_ipsec_error_notify_suppressed_total{reason="handshake-unauthenticated"}`
must rise by exactly twenty. The hold must lift before Ze's last retransmission,
32 seconds after its request (`retransmitBase`, `retransmitBackoff` and
`maxRetransmissions` in `fsm.go`), and the checker refuses a run that took
longer. Ze must then establish the IKE SA whose initiator SPI the forgeries
named, and pass traffic over it. With the initiator fix reverted, the first
forgery ends the handshake, so the counter stays still and Ze establishes a new
SA under a new initiator SPI.

<!-- source: internal/le/interoplab/ipsec/unprotected_response.go -- checkInitiatorSurvivesUnprotectedAuthResponse, holdAuthResponses, zeLastAuthRetransmitOffset -->
<!-- source: internal/component/ike/engine/mobike.go -- mobikeAuthOffer -->

### The outer DF bit and ICMP errors on a Child SA (RFC 4301)

`tunnel-df-treatment` proves RFC 4301 Section 8.1 on the wire. Ze initiates with
`df-bit clear` (`ze.conf`), then the checker reloads it with `df-bit copy`
(`ze-copy.conf`, the same file but for that leaf) and waits for the replacement
Child SA. In each phase Ze pings strongSwan's inner address three times with
`-M do` (inner DF set) and three times with `-M dont` (inner DF clear).
strongSwan counts every ESP packet from Ze in an nftables table on its input
hook, one rule per value of the outer header's DF bit (`ip frag-off & 0x4000`),
so the bit is read as the peer receives it. Under `clear` all six packets must
arrive with DF clear. Under `copy` each must carry its inner bit. Each burst
must move exactly one counter by exactly three. `show vpn ipsec dataplane sa`
must also report the phase's `df-bit` on Ze's outbound SA, with
`options-known` true. Each phase judges the wire first and the readback last,
and judges all three even when one has failed, so a red reports every
observation that disagreed. Each refusal names its assertion: the clear phase's
DF-set burst is 1, its DF-clear burst 2 and its readback 3; the copy phase's
are 4, 5 and 6. iptables cannot read
the bit on Ze's kernel: its only match for an arbitrary header bit is xt_u32,
which the kernel does not build. So the strongSwan image carries `nftables`.
`df-bit set` is not a phase, because every dataplane refuses it at commit.

`icmp-error-payload-check` proves RFC 4301 Section 6.2 for an ICMP error
addressed to Ze itself. The checker turns forwarding on in strongSwan's
container (the scenario sets `writesPeerSysctl`). It routes Ze's inner prefix
there with the preferred source 10.9.9.9, which no selector covers. Ze then
sends echo requests with TTL 1, and strongSwan answers each with Time Exceeded
from 10.9.9.9. The consistent error embeds Ze's echo to 10.1.0.77, which
crossed the SA. charon carries it over the SA because of `icmp = yes`
(`XFRM_POLICY_ICMP`), and Ze must deliver it: `Icmp.InTimeExcds` moves in Ze's
`/proc/net/snmp`, and ping prints the error. The inconsistent error embeds Ze's
echo to 10.7.0.5, which left in the clear through `ze.conf`'s outbound bypass.
For that step the checker adds a strongSwan out policy for 10.9.9.9, bound to
the SA's reqid. Ze must drop the error: `Icmp.InTimeExcds` stays still. In
both steps strongSwan's `Icmp.OutTimeExcds` must move and Ze's inbound ESP byte
counter must advance. Without that, a dropped error could be one that never
reached Ze over the SA. A forwarded error is out of scope
(`LL-XFRM-ICMP-TRANSIT`, `docs/architecture/linux-limitations.md`).

Each scenario owes a red run before it counts as evidence ("Prove a scenario
discriminates"). The harness rebuilds the Ze image with each private fault:

| Scenario | Break | Expected red |
|----------|-------|--------------|
| `tunnel-df-treatment` | `xfrmDFFlag` answers false for `DFClear` | assertion 1: the clear phase's DF-set burst arrives with DF set. Assertion 3, the readback, is red beside it, because it reads the same flag back |
| `tunnel-df-treatment` | `xfrmDFFlag` answers true for `DFCopy` | assertion 4: the copy phase's DF-set burst arrives with DF clear. Assertion 6, the readback, is red beside it; assertions 1 to 3 pass |
| `icmp-error-payload-check` (c) | `xfrmStateFromParams` no longer sets `state.ICMP` | the consistent error is not delivered, with strongSwan generation and Ze's inbound ESP carriage observed |
| `icmp-error-payload-check` (d) | P widens the inbound IPv4 tunnel protect policy's source in `xfrmPolicyFromParams`. S widens the inbound IPv4 tunnel state selector's source in `xfrmStateFromParams`, each to `0.0.0.0/0` | P alone and S alone pass. Together they deliver the inconsistent error and fail its packet assertion |

<!-- source: internal/le/interoplab/ipsec/dftreatment.go -- checkTunnelDFTreatment, judgeDFPhase, dfAssertion, installOuterDFCounters, judgeOuterDF, requireDataplaneDF -->
<!-- source: internal/le/interoplab/ipsec/icmperror.go -- checkICMPErrorPayloadCheck, icmpErrorRoutes, carryErrorSourceOverSA, icmpErrorObservation -->
<!-- source: test/interop-ipsec/Dockerfile.strongswan -- nftables -->

For (d), run clean, P alone, S alone, P and S together, then clean. The
single-fault passes show that either selector still rejects the inconsistent
error. Preserve the negotiated traffic selectors and every other state and
policy field. Template-free BYPASS and DISCARD entries keep their selectors.
<!-- source: internal/component/ike/dataplane/xfrm_linux.go -- xfrmStateFromParams, xfrmPolicyFromParams -->

### An operator DISCARD entry and a PAD sub-tree (RFC 4301)

`spd-discard-entry` proves RFC 4301 Section 4.4.1's DISCARD disposition on the
default configuration: no `unmatched` leaf, no `icmp-error-check` leaf, and the
entry's order, direction and protocol at their defaults. Ze initiates a
policy-based tunnel for 10.2.0.0/24 === 10.1.0.0/24, and the entry
`drop-swan-upper` discards 10.2.0.0/24 <-> 10.1.0.128/25, inside the Child SA's
selectors. Its order of 1000 ranks it before the peer's policy-priority of 2000.
strongSwan's Child SA covers the whole /24, and charon installs its policies as
`XFRM_POLICY_ALLOW` with the SA's template (`add_policy_internal` in
`kernel_netlink_ipsec.c`, strongSwan 6.1.0), so strongSwan carries the upper
half like the rest. The checker requires, in numbered assertions: Ze's echo to
10.1.0.1 crosses the tunnel in all four directions (3); Ze's echo to
10.1.0.200 is all lost, Ze's `XfrmOutPolBlock` rises by the echoes sent and
Ze's outbound SA moves no byte (4); strongSwan's echo from 10.1.0.200 is all
lost, strongSwan's outbound SA and Ze's inbound SA move bytes, and Ze's
`XfrmInPolBlock` rises by the echoes sent (5); both peers still list the IKE SA
established, the ESP SPIs are unchanged, and 10.1.0.1 still crosses (6).

`pad-subtree-identity` proves RFC 4301 Section 4.4.3.1's sub-tree match for an
ID_FQDN. Ze initiates with `remote-id ".example.com"`. strongSwan first asserts
`id = vpn.example.com`, which `identification_create_from_string`
(`identification.c`) reads as ID_FQDN, and Ze must authenticate it (1) and carry
traffic (3). The checker then writes a conf.d file that changes strongSwan's
local id alone to `vpn.notexample.com`, which ends in the characters
`example.com` but lies outside the sub-tree, loads it (`merge_config` in
`vici_config.c` replaces the connection), and clears Ze's SAs so Ze redials. Ze
sends no IDr, so charon answers with its configured id (`build_r` in
`ike_auth.c`). charon's own log must show it authenticating as the second id
(6), and Ze must log `ike: remote AUTH verification failed` naming
`vpn.notexample.com` and `.example.com` (7, 8), list no established IKE SA (9)
and hold no ESP state (10). charon is not read after the refusal: as the
responder it lists its side established once it has answered.

| Scenario | Break | Expected red |
|----------|-------|--------------|
| `spd-discard-entry` | `spdPolicyHasDirection` answers false for `SADirOut` | assertion 4: Ze's echo to 10.1.0.200 crosses the tunnel |
| `spd-discard-entry` | `spdPolicyHasDirection` answers false for `SADirIn` | assertion 5: every echo is still lost to Ze's out BLOCK, but `XfrmInPolBlock` stays still |
| `pad-subtree-identity` | `textIdentityMatches` answers true for a sub-tree whatever the name | assertion 7: Ze authenticates `vpn.notexample.com` and logs no refusal |
| `pad-subtree-identity` | `textIdentityMatches` answers false for a sub-tree | assertion 1: Ze refuses `vpn.example.com` |

<!-- source: internal/le/interoplab/ipsec/spddiscard.go -- checkSPDDiscardEntry, requireDiscarded, requireESPStill, requireTunnelStayedUp -->
<!-- source: internal/le/interoplab/ipsec/padsubtree.go -- checkPADSubtreeIdentity, loadOutsideIdentity, requireZeIKENotEstablished -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdPolicyHasDirection -->
<!-- source: internal/component/ike/engine/remote_id.go -- textIdentityMatches, checkRemoteIdentity -->

### A spoke whose tunnel is down

Three scenarios ask whether traffic for a peer whose tunnel is down leaves Ze in the clear
([the design rule](https://github.com/ze-software/ze/blob/main/docs/architecture/core-design.md#design-decisions)). Ze is a hub with `10.0.0.0/8` on its
own side of both tunnels. Spoke A is `10.1.0.0/16` and spoke B is `10.2.0.0/16`, both in one
charon with two outer addresses. Spoke B is up throughout. All three ran red on 2027-01-01,
before Ze had [the holds](https://github.com/ze-software/ze/blob/main/docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md#the-holds): the echoes of spoke B
to spoke A left in the clear, and under `unmatched bypass` so did those of the hub and of its
LAN. With the holds all three are green since the same day.

| Scenario | The configuration of Ze |
|----------|-------------------------|
| `hub-spoke-down-no-cleartext-leak` | The default: `unmatched discard`, both peers at `policy-priority` 2000 |
| `hub-spoke-unmatched-bypass-no-cleartext-leak` | The same with `unmatched bypass` |
| `hub-spoke-ranked-no-cleartext-leak` | The default, with spoke B at 1000 and spoke A at 2000 |

One checker serves the three. First spoke B sends to `10.3.0.5`, which is on the hub's own
side and behind no tunnel. Every echo must reach strongSwan in the clear. This control shows
that the counter sees a clear packet and that the hub delivers. Then a host of spoke B, the
hub itself and a host of its LAN each send to `10.1.0.5`, in three phases: spoke A was never
up, spoke A is up, spoke A is down again.

| Phase | What must be true |
|-------|-------------------|
| Spoke A is down | No packet is clear. Ze's inbound SA from spoke B advanced, so the echoes of spoke B reached Ze |
| Spoke A is up | No packet is clear, and Ze's SA toward spoke A advanced for each of the three: the same packets are carried encrypted. Then a host of spoke A sends to `10.2.0.6`, a host of spoke B, and Ze's SA toward spoke B has to advance |

The last probe tells the ranks apart. In `hub-spoke-ranked-no-cleartext-leak` spoke B ranks
before spoke A, so the packet meets the forward entry of spoke B before the inbound entry of
spoke A. The two other scenarios pass it with a forward entry that refuses such a packet.

The counters are in an nftables chain on strongSwan's PREROUTING hook, before its routing
drops the packets, and count only packets with no IPsec behind them (`meta ipsec missing`).
Every phase runs before anything is judged, so a red names each origin and each phase with
clear packets. It also prints Ze's XFRM policies.

<!-- source: internal/le/interoplab/ipsec/hubspoke.go -- checkHubSpokeNoCleartextLeak, requireHubDelivery, hubPhase, hubSend, hubSpokeAProbe, judgeHubSightings, installHubCounters -->
<!-- source: test/interop-ipsec/scenarios/hub-spoke-down-no-cleartext-leak/ -- the default configuration -->
<!-- test: internal/le/interoplab/ipsec/hubspoke_test.go TestJudgeHubSightings, TestHoldsTemplateComparesTheWholeLine -->

### A planned restart under traffic

Two scenarios ask whether a restart sends the traffic of a tunnel in the clear
([the rules that outlive ze](https://github.com/ze-software/ze/blob/main/docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md#the-rules-that-outlive-ze)).
They use the networks and the counters of the scenarios above. Ze initiates one tunnel to the
peer `branch`. An OSPFv3 entry with IPsec stands beside the tunnel, because both plugins write
their policies through one backend. Before Ze kept its rules over a restart, `ze request
restart` put 67 clear packets on the wire (2 January 2027). Since it keeps them, both scenarios
are green, and the tunnel was back about 4 seconds after that command and 2 seconds after the
restart of the plugin.

| Scenario | The configuration of Ze |
|----------|-------------------------|
| `planned-restart-no-cleartext-leak` | `unmatched bypass`, so a packet that no rule stops leaves in the clear and is counted |
| `planned-restart-unmatched-discard-no-cleartext-leak` | The default, `unmatched discard`. The forwarding default of the kernel is blocked too, so what the next Ze finds and gives back is different |

One checker serves both. Ze itself and a host of its LAN each send ten echoes a second from
before the first restart to the end. Then:

| Step | What must be true |
|------|-------------------|
| `ze request plugin restart ike` | The tunnel is back with new SAs within 90 s and carries the packets of both senders. The OSPFv3 SA and policy are still there. No packet was clear |
| `ze request restart` | The same for the tunnel, and no packet was clear. Between the two processes the kernel held the tunnel entry, and no SA of the tunnel |
| The control: Ze is killed, and `ze ipsec hold remove` runs | The same counter sees clear packets within 10 s. So a zero before means that none was clear |

Both restarts run before anything is judged, so a red carries both. The run prints the time from
each command until the tunnel was back.

**How Ze is started again.** No systemd runs in the container. A shell loop (`restartingZe`) does
what systemd does for `ze.service`: when Ze exits with status 75, it writes down what
`ip xfrm state` and `ip xfrm policy` list, waits 3 seconds, and starts Ze again. After any other
end it keeps the container, because the network namespace and its rules would end with it. A
scenario asks for the loop with `restartsZe` in `scenarioCheckers`.

<!-- source: internal/le/interoplab/ipsec/plannedrestart.go -- checkPlannedRestartNoCleartextLeak, restartingZe, watchRestart, betweenTwoEngines, requireClearWithoutRules -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- scenarioCheck.restartsZe -->
<!-- source: test/interop-ipsec/scenarios/planned-restart-no-cleartext-leak/ze.conf -- unmatched bypass, and the OSPFv3 entry -->
<!-- test: internal/le/interoplab/ipsec/plannedrestart_test.go TestJudgeRestarts, TestTunnelReplaced, TestJudgeBetween, TestRestartingZeKnowsTheStatus -->

### All IPv4 traffic of a LAN through one policy-based tunnel

`all-traffic-of-a-lan` proves AC-1 of `spec-ipsec-tunnel-for-every-address-drops-the-lan`
against strongSwan 6.1.0 under `unmatched discard`. Ze configures `traffic-selector 1` with
`local prefix 10.2.0.0/24` and `remote prefix 0.0.0.0/0`, `icmp-error-check false`, and
`policy lan-stays-here action bypass order 1999` (`10.2.0.0/24` to `10.2.0.0/24`), while
strongSwan accepts `local_ts = 0.0.0.0/0` and `remote_ts = 10.2.0.0/24`. A third container
(`lan`, `needsLANHost`) runs without IPsec policies at `10.2.0.10` behind Ze so forwarded
LAN traffic traverses Ze's FWD and OUT lookups without strongSwan's own `0.0.0.0/0 ->
10.2.0.0/24` policies capturing LAN-to-Ze clear traffic. The checker proves: (1) echoes from
the LAN host to a host behind the tunnel (`198.51.100.5`) and an Internet address
(`203.0.113.5`) complete without loss and advance all four simplex ESP SA byte counters; (2)
echoes between the LAN host (`10.2.0.10`) and Ze's LAN IP (`10.2.0.1`) succeed in both
directions in the clear via `lan-stays-here` with all four ESP counters still; and (3)
forged clear packets from the WAN with a source behind the tunnel (`198.51.100.99`) toward
Ze's LAN IP and a LAN host are dropped (`XfrmInTmplMismatch` rises, ESP counters stay still).

<!-- source: internal/le/interoplab/ipsec/alltrafficlan.go -- checkAllTrafficOfALAN, requireClearLANRoundTrips, requireForgedClearDropped -->
<!-- source: test/interop-ipsec/scenarios/all-traffic-of-a-lan/ -- F-1 scenario configuration -->

### Address-group traffic selectors (RFC 7296)

`responder-address-group-subnets` and `initiator-address-group-subnets` prove
policy address-group expansion on IKEv2 `traffic-selector` leaves in both roles
against strongSwan 6.1.0. In both scenarios, Ze defines `policy address-group
sites { cidr [ 10.2.0.0/24 ]; }` and `policy address-group branches { cidr [
10.1.0.0/24 10.3.0.0/24 ]; }` and configures one entry `traffic-selector 1 {
local { prefix @sites; } remote { prefix @branches; } }`.

- `responder-address-group-subnets` (`checkResponderAddressGroupSubnets`) runs
  Ze as responder while strongSwan proposes `local_ts = 10.1.0.0/24,
  10.3.0.0/24` and `remote_ts = 10.2.0.0/24`.
- `initiator-address-group-subnets` (`checkInitiatorAddressGroupSubnets`) runs
  Ze as initiator proposing TSi `10.2.0.0/24` and TSr `10.1.0.0/24,
  10.3.0.0/24` to strongSwan.

Both checkers run `checkAddressGroupSubnets` and require five numbered
assertions: (1) IKE SA, Child SA `ze-child`, and XFRM states established on
both peers, (2) exact negotiated selector sets matching both pairs on kernel
XFRM policies, strongSwan `swanctl --list-sas` (`requireSwanChildSelectors`),
and Ze `show vpn ipsec dataplane policy | json` (`requireZeDataplaneProtectPairs`)
plus the expected Ze `is-initiator` role (`checkZeIKERole`), (3) inner host
loopbacks and routes installed for both branches (`10.1.0.5`, `10.3.0.5`), the
site (`10.2.0.5`), and an off-policy host (`10.4.0.5`), (4) bidirectional ICMP
echo traffic across both branches advancing all four directional ESP SA
counters, and (5) off-policy probes in both directions suffering 100% packet
loss while Ze's `XfrmOutPolBlock` and `XfrmInPolBlock` rise and all four
directional ESP SA counters stay unchanged (`requireOffPolicyUntouched`).

<!-- source: internal/le/interoplab/ipsec/address_group_subnets.go -- checkResponderAddressGroupSubnets, checkInitiatorAddressGroupSubnets, checkAddressGroupSubnets, checkZeIKERole, requireSwanChildSelectors, requireZeDataplaneProtectPairs, requireOffPolicyUntouched -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- scenarioCheckers -->

### Live ESP form changes

`esp-form-change` keeps one Child SA while strongSwan sends bare ESP, then
ESP-in-UDP, then bare ESP again. Each phase requires all four directed ESP
byte counters to advance. The helper observes the outgoing form, SPI and
sequence through AF_PACKET and requires the matching marked ICMP echo reply.
The checker requires increasing wire sequences and unchanged directed SPIs,
reqids and selectors on both peers. A missing state, unreadable mismatch
counter, raw-socket drop, rekey or deletion fails the check. A whole bare
packet can be rewritten before XFRM, so its mismatch counter can stay unchanged.
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkESPFormChange -->
<!-- source: internal/le/interoplab/ipsec/espformchange.go -- runESPFormPhases, readESPFormStates, readESPFormReceipt -->

The development helper `/usr/bin/ipsec-peerform` runs inside strongSwan's
container. It uses atomic `XFRM_MSG_MIGRATE_STATE` and has no delete/recreate
fallback. It accepts only an exact IPv4, unmarked software tunnel SA without
an interface ID or ESN. Extended replay-window metadata for a non-ESN SA is
supported. Each process has a ten-second bound. This helper is staged into
the lab image and is not a shipped Ze command.
<!-- source: internal/le/interoplab/ipsec/peerform/socket_linux.go -- projectState, migrate -->
<!-- source: internal/le/interoplab/ipsec/peerform/main.go -- run -->
<!-- source: internal/le/interoplab/ipsec/register_images.go -- init -->

These marked probes use whole packets. The separate kernel test
`TestRFC4301BareESPOnTemplatedSAIsPolicyChecked` exercises whole and fragmented
bare ESP through the fast and complete receive paths. It checks delivery,
state-selector refusals and an explicit inbound SPD DISCARD under the production
policy set. The form-switch scenario does not replace that fragment proof.
<!-- source: internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go -- TestRFC4301BareESPOnTemplatedSAIsPolicyChecked -->

### The ESP form fast path under a firewall rule

`esp-form-firewall-drop` proves that Ze's ESP form fast path never carries a
peer's bare ESP past a firewall rule that drops ESP on the input path. The
peers disagree about the ESP form as in `esp-form-change`: strongSwan
initiates, floats IKE to UDP 4500 with no NAT, and still sends bare ESP,
because `build_i` (`src/libcharon/sa/ikev2/tasks/child_create.c`, strongSwan
6.1.0) sets `child.encap` from `COND_NAT_ANY`. Ze's `ze.conf` holds one inet
table whose input chain accepts by policy and drops `protocol esp` in the
`drop-esp` term, so IKE on UDP 500 and 4500 passes. The fast path rewrites at
tc ingress, ahead of every netfilter hook, so with that rule in the kernel it
keeps its gate shut and the rule judges the bare ESP.

The checker first waits for `show doctor | json` to answer
`doctor-ipsec-esp-form-firewall` naming `ze_espdrop` and `drop-esp`. A ping
from Ze then proves the Child SA carries ESP toward strongSwan. strongSwan's
ping to Ze must advance strongSwan's outbound SA, lose every echo request,
leave Ze's inbound SA still, raise the `drop-esp` counter of
`show firewall ruleset espdrop | json` by at least the echo requests, and
leave Ze's `XfrmInStateMismatch` still, so no bare ESP reached XFRM through
the complete path either.

| Scenario | Break | Expected red |
|----------|-------|--------------|
| `esp-form-firewall-drop` | `writeGateLocked` writes `espFormFastPathGateOpen` whatever it is given | strongSwan's echo requests are rewritten past the rule and answered, and the `drop-esp` counter stays still |

<!-- source: internal/le/interoplab/ipsec/espformfirewall.go -- checkESPFormFirewallDrop, waitESPFormFirewallFinding, espFirewallDropped, assertESPStill -->
<!-- source: internal/component/ike/dataplane/espform_fastpath_gate_linux.go -- writeGateLocked, publishFirewall -->

### IPsec address movement

`mobike-initiator` moves Ze; `mobike-responder` moves strongSwan. Each native
checker adds a new outer address, selects it as the route's source, then removes
the old address without reloading either daemon or initiating another IKE SA.

The checker requires the same IKE and Child SPIs before and after movement, the
new UDP 4500 endpoints, unchanged inner selectors, and exactly the original two
directed XFRM states on each peer. It sends lossless pings in both directions and
requires all four directed ESP byte and packet counters to advance. A replacement
tunnel, a stale direction, or a one-way success does not satisfy the scenario.

The Docker host must support `XFRM_MSG_MIGRATE_STATE`. A kernel without atomic live
ESP migration cannot run this scenario: Ze does not negotiate MOBIKE there. The
checker does not convert that missing prerequisite into a pass, and the suite
does not reach it on such a kernel: the Docker host kernel check refuses the
run first, naming `ipsec-mobike (CONFIG_XFRM_MIGRATE)`.

<!-- source: internal/le/interoplab/ipsec/mobike.go -- checkMOBIKEInitiator, checkMOBIKEResponder -->

### `local-address auto` with `interface`

| Scenario | Proves |
|----------|--------|
| `local-address-auto-uses-interface` | AC-4: Ze sets both `vpn ipsec interface eth0` and `local-address auto` with `mobike = no` and `encap = no` on strongSwan. After establishing from `172.28.0.2[4500]` (Ze offers MOBIKE in `IKE_AUTH`, floating to UDP 4500 even when strongSwan disables MOBIKE), the checker adds secondary `172.28.0.8/24` on `eth0`, replaces the route to `172.28.0.3/32` with `src 172.28.0.8`, confirms `ip route get 172.28.0.3` prefers `src 172.28.0.8`, clears Ze's SAs, waits for a new IKE SA initiator SPI on strongSwan, and requires strongSwan to report Ze at `172.28.0.2[4500]` (refusing `172.28.0.8`) |

<!-- source: internal/le/interoplab/ipsec/local_address_auto.go -- checkLocalAddressAutoUsesInterface, preferSecondaryRouteSource, parseLocalAddressAutoSwanSA, swanSAHasNewInitiatorSPI, requireSwanRemoteEndpoint, routeGetPrefersSource -->
<!-- test: internal/le/interoplab/ipsec/local_address_auto_test.go TestLocalAddressAutoUsesInterfacePasses, TestLocalAddressAutoUsesInterfaceRejectsRouteSource, TestLocalAddressAutoUsesInterfaceRejectsUnpreferredRoute, TestLocalAddressAutoUsesInterfaceRejectsUnchangedSPI -->

### The IPsec NAT box

A scenario that carries `nat.conf` starts a third container, `nat`, at
172.28.0.5. It is keyed on that file exactly as strongSwan is keyed on
`swanctl.conf` and FRR on `frr.conf`, and it is started FIRST so its addresses
answer ARP before either daemon sends a datagram.

It exists because RFC 7296 Section 2.23.1 is only reachable across a REAL
translation. `natt-transport-inner-checksum` and `natt-tunnel-inner-checksum`
reach the UDP-encapsulated path through strongSwan's `encap = yes`, which fakes
the NAT_DETECTION_SOURCE_IP hash with no middlebox on the path. The pre-NAT
address and the observed address are therefore equal in those two, every
Section 2.23.1 substitution is the identity, and its absence cannot show. That is
the fourth vacuity trap above: the asserted bytes reach the peer by a path the
mechanism under test does not touch.

`nat.conf` is one translation per line, `<real> <public>`. The box gives itself
each public address as a SECONDARY address on `eth0`, then installs one DNAT rule
in PREROUTING and one SNAT rule in POSTROUTING per line. Three consequences are
load-bearing:

- **No peer needs a route.** Both public addresses sit inside the lab bridge's own
  prefix, so a peer resolves them by ARP and the box answers. A NAT on its own
  segment would need a second Docker network, and `interoplab.ScenarioPlan` carries
  one `NetworkSpec` that the BGP suite shares.
- **Both addresses of a crossing datagram are rewritten,** which is the two-NAT
  figure of Section 2.23.1 drawn with one box, and it is what makes all four
  NAT_DETECTION comparisons mismatch.
- **The rules carry no port and no protocol.** IKE floats from UDP 500 to UDP 4500
  mid exchange, so a port-scoped rule would translate the handshake and drop the
  ESP that follows.

Three of the scenarios that use it differ in one variable each. The two transport
scenarios differ in ROLE, because the substitution has two producers and a single
scenario cannot fail on one of them. `real-nat-tunnel-control` differs from them in
MODE, and it does two jobs: it proves the substitution stays out of tunnel mode, and
it makes a red transport scenario readable, because a broken topology reds it too.
Its selectors are INNER addresses the box never sees, which is the one selector pair
in this lab a translation cannot move.

Two more transport scenarios rekey across the box after an IKE SA rekey, one per
role. `real-nat-transport-rekey-after-ike-rekey` has strongSwan rekey the IKE SA and
then the transport Child SA, so Ze's responder judges a Child SA rekey on the
successor IKE SA exactly as one before it. `real-nat-transport-ze-initiator-rekey-after-ike-rekey`
has strongSwan rekey the IKE SA and Ze's own Child SA lifetime rekey the transport
Child SA; it proves the working path only, because strongSwan's answer already names
Ze's own addresses and the scenario passes with the fix broken. Its discriminating
proof is two unit tests in `internal/component/ike/engine`:
`TestTransportChildRekeyAfterIKERekeySubstitutesBehindNAT/ze_rekeys` at the rekey
producers, and `TestTransportChildRekeyAfterIKERekeyThroughSession/ze_rekeys` through
the session entry point.

#### The port column and the rebind step

A row may carry a third column, `<real> <public> <port>`: the public port the
box maps that peer's UDP 4500 to. 0, 500 and 4500 are refused, because a mapping
to any of them could not tell an encapsulation port taken from the IKE SA from a
constant (RFC 3948 Section 2.1: "the Source Port and Destination Port MUST be the
same as that used by IKE traffic,"). For such a row `natSetupScript` emits a port
SNAT for UDP source port 4500 AHEAD of the row's address SNAT, and no DNAT: the
peer initiates and conntrack reverses the replies. The other peer keeps its own
address, so it is not behind a NAT. That is the precondition of the endpoint
adoption the rebind step drives, and it is why the peer behind the port
translation reaches the other one by a host route via its own public address,
which the checker installs before it initiates (`natPortEstablish`).

The rebind step (`natRebind`) replaces the port rule with one to a second public
port and deletes the box's UDP conntrack entries with `conntrack -D -p udp`
(`conntrack-tools` in `Dockerfile.nat`). The flush is needed because a NAT rule
applies to a flow's first packet only, and the peer's keepalives and DPD keep the
old entry alive. The step fails when conntrack prints no deleted count, and when
`conntrack -L` afterwards still holds a flow from strongSwan's UDP 4500 mapped to
the first public port (`conntrackDeletedCount`, `conntrackStaleMapping`). A flush
that did nothing then fails at once, rather than as a 90 s wait for a move that
cannot come. The peer's next DPD then reaches Ze from the new port, Ze adopts it,
and the checker waits for exactly one of Ze's four rebind log lines.

The two rebind scenarios set `mobike = no` in `swanctl.conf`. strongSwan offers
MOBIKE by default. When MOBIKE is negotiated, Ze correctly refuses to adopt the new
source of an authenticated IKE packet, because RFC 4555 Section 3.8 says "The host
not behind a NAT MUST NOT use these dynamic updates for IKEv2 packets". The peer
must send UPDATE_SA_ADDRESSES instead. Ze logs that refusal at Debug, so a
scenario that loses the setting shows the reason in Ze's log.

| Scenario | Proves |
|----------|--------|
| `real-nat-port-translated-ze-responder` | tunnel mode: outbound encap dport 14500, traffic both ways; after the remap the row 1 "migrated" line, dport 14501 on the SAME SPI, traffic both ways |
| `real-nat-port-translated-transport-ze-responder` | transport mode: after the remap the row 2 "rekeyed" line with `reason="transport mode"`, dport 14501 on a NEW SPI, traffic both ways |
| `real-nat-port-translated-eap-ze-responder` | the EAP-TLS responder's first Child SA encapsulates to dport 14500 |
| `responder-eap-tls12` (no NAT) | a strongSwan EAP-TLS client pinned to TLS 1.2 completes the TLS handshake through ze's Finished, ze refuses to export the RFC 5216 Section 2.3 MSK because the session has no RFC 7627 extended master secret, charon receives EAP-Failure, and neither end installs an XFRM state (`checkResponderEAPTLS12`) |

None of the open-source IKEv2 implementations surveyed sends RFC 7627 from an
EAP-TLS initiator on TLS 1.2: strongSwan through 6.1.0 defines the extension
constant and never sends it, Libreswan has no EAP-TLS initiator, and OpenIKED
has no EAP-TLS. So `responder-eap-tls12` asserts the
refusal, and the extended master secret stays required (owner decision,
2026-10-21).

All four have run in the nightly ipsec-interop suite. In the 2026-10-17 run the
two rebind scenarios and `responder-eap-tls12` were red, and
`real-nat-port-translated-eap-ze-responder` passed, possibly vacuously (see the
next sentence). On 2026-10-17 the two rebind scenarios got `mobike = no`. In the same change,
`waitZeOutboundEncap` stopped accepting an outbound state at any port: it had
read a drained `textbuf.Buffer` inside its poll and so matched "". No run since
these fixes was recorded until 2026-10-21, when all four ran green in the
Docker lab. The tunnel and transport rebind scenarios went red under their
reverted fixes. `responder-eap-tls12` went red when crypto/tls was patched to
export keying material without RFC 7627: charon then established the IKE SA,
and assertion 3 (EAP-Failure) timed out. The EAP port scenario sets
`mobike = no`: with MOBIKE negotiated, Ze records the observed endpoint at the
first IKE_AUTH (RFC 4555 Section 3.3, `handleAuthRequest`), so the EAP
responder's own adoption never set the ports and removing it stayed green. With
MOBIKE off, removing the adoption line in `handleResponderEAP` goes red: Ze
refuses the IKE_AUTH Child SA because the peer has no authenticated IKE
endpoint yet.

<!-- source: internal/le/interoplab/ipsec/nat.go -- readNATConfig, natSetupScript, natPortRule -->
<!-- source: internal/le/interoplab/ipsec/natport.go -- natPortEstablish, natRebind, conntrackDeletedCount, conntrackStaleMapping, waitRebindLine, waitZeOutboundEncap, checkResponderEAPTLS12 -->
<!-- source: internal/component/ike/engine/sa.go -- adoptAuthenticatedEndpoint, the MOBIKE refusal -->

`real-nat-rebind-repeated-request-ze-responder` uses the transport rebind topology to
prove where Ze answers a request that strongSwan repeats from a new port. RFC 7296
Section 2.11: a responder "MUST respond to the address and port from which the
request was received." A repeat moves no endpoint, so the other rebind scenarios,
whose next new DPD request moves it, do not see the difference.

| Step | What the checker observes |
|------|---------------------------|
| The box drops Ze's answer to one DPD request | charon logs `retransmit K of request with message ID N` and no `parsed INFORMATIONAL response N`, and the box counted Ze's answer at port 14500 |
| `natRebind` moves the mapping to 14501, and the drop goes | the checks of `natRebind`, then a new reading of the two counters |
| charon repeats request N | charon reads response N, conntrack maps the flow to 14501, and the box counted an IKE message toward 14501 and none toward 14500 |
| The SA goes on | the same two IKE SPIs, traffic both ways, and no `giving up after` |

The rules sit in the raw table of the box. Connection tracking rewrites the
destination after that table, so a filter rule sees port 4500 for both public
ports. Ze sends a NAT keepalive of 29 octets toward 14500 every 20 seconds, so the
checker reads octets beside packets: only a longer packet is an IKE message.
`ze.conf` sets Ze's own DPD interval to an hour, so that no request of Ze's reaches
either counter. A Ze that answers at the stored endpoint fails at the first repeat
after the move, with the two counts in the message.

<!-- source: internal/le/interoplab/ipsec/natrepeat.go -- checkRealNATRebindRepeatedRequestZeResponder, holdOneAnswer, natAnswerRule, parseNATPortCounter, repeatOutcome -->

Two more scenarios reuse the tunnel-control topology to drive `show mtu` across a
real NAT. `mtu-tunnel-sizing-strongswan` binds the tunnel to an xfrm interface,
clamps the route the box forwards over to 1400 (`ip route replace ... mtu 1400`,
which Linux honors when it forwards), and requires the measured path, the derived
ceiling over the negotiated transform behind UDP encapsulation, the recommended
interface MTU and its command; an iputils `ping -M do` at the old size MUST lose
every packet and one at the recommended size MUST lose none. `mtu-nat-installed-endpoint`
requires the peer measurement and the tunnel row to target the box's face, the
address the Child SA carries ESP to, and never the peer's real address, where no
ESP arrives. The ze lab image installs `iputils` for `-M do`, so every IPsec
scenario's ping is the iputils one.

`ike-padded-probe-strongswan` reuses the sizing topology to drive the padded IKE
path probe (`docs/architecture/diagnostics/path-mtu.md`, "The IKE prober") where
ICMP cannot see the clamp. The checker keeps the 1400 clamp for UDP and ESP, routes
ICMP past it through a policy-routing table (`exemptICMPFromClamp`, so an echo
crosses at 1500), and drops every Fragmentation Needed the box would send Ze
(`dropTooBigToward`). The ICMP search then measures 1500, the padded INFORMATIONAL
asks 1500 on UDP/4500, its DF copy vanishes, its DF-clear retransmission crosses
the box fragmented and strongSwan answers it, and the descent settles on 1400 with
`prober: ike`. Each `show mtu` runs DETACHED (`zeShowMTUDetached`): a probe the
peer never answers holds the request window for 30 s before the SA is deemed
failed, longer than one docker exec is given, so the shell writes the document to
a file and the checker polls for the marker. A second run races `swanctl --rekey`,
and a third cuts strongSwan's reassembly memory (`dropFragmentsAtPeer`,
`net.ipv4.ipfrag_high_thresh`) so no fragmented datagram is ever reassembled: an
`iptables -f` rule matches nothing on either container, because conntrack
defragments before any chain runs. The SA then fails exactly once and the row
names `sa-failed` and the size. Before each lossless ping the checker waits until
Ze lists the Child SA with its selectors (`waitZeSelectors`): after the SA is
re-established Ze lists the IKE SA before it installs the Child SA, so a ping sent
on the IKE state alone can meet no XFRM state.

<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkMTUTunnelSizingStrongSwan, checkMTUNATInstalledEndpoint, checkIKEPaddedProbeStrongSwan, mtuClampedPath -->
<!-- source: internal/le/interoplab/ipsec/helpers.go -- exemptICMPFromClamp, dropTooBigToward, dropFragmentsAtPeer, zeShowMTUDetached, waitZeSelectors -->
<!-- source: test/interop-ipsec/Dockerfile.ze -- iputils -->

<!-- source: internal/le/interoplab/ipsec/nat.go -- readNATConfig, natSetupScript -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkRealNATTransport, checkRealNATTunnelControl -->

### The IPsec name server

A scenario that carries `dns.conf` starts a name server container, `dns`, at
172.28.0.8, keyed on that file as the NAT box is keyed on `nat.conf`. It exists so
Ze's `remote-address` can be a DNS name: RFC 7296 Section 2.23 NAT detection must
then hash over the address the name resolved to, which no scenario with a literal
reaches.

`dns.conf` is one record per line, `<name> <ipv4>`. The lab refuses an empty file, a
malformed line, a name given twice, an address outside the lab network and the
server's own address, before any container starts (`readDNSConfig`). The image is
Alpine with dnsmasq (`Dockerfile.dns`), built only when a planned scenario carries a
`dns.conf`.

Two choices are load-bearing:

- **The container starts with no server running.** A checker calls `startDNS` when
  its scenario wants the names to answer, which runs dnsmasq with one
  `--host-record` per line, no upstream and no hosts file, then waits until
  `nslookup` over the lab network returns every record. So a scenario can boot Ze
  while DNS is down and bring it up later, the home CPE's "boot before DNS" case.
- **Ze asks this server and nothing else.** Each DNS scenario's `ze.conf`
  configures `system { name-server 172.28.0.8 { source-address auto; } dns { timeout 1; } }`,
  so Ze resolves `vpn.example.net` strictly through its own DNS client and never
  reads `/etc/resolv.conf`. The lab mounts a decoy `resolv.conf` naming
  `172.28.0.9` alone over Ze's `/etc/resolv.conf` (replacing Docker's embedded
  resolver) and starts a decoy dnsmasq listener on `172.28.0.9` verified live by
  a canary query (`canary.decoy.invalid`) and answering `vpn.example.net` with a
  wrong address (`172.28.0.99`). While dnsmasq on `172.28.0.8` is down a query is
  refused at once, so the DNS-down phase measures Ze's backoff rather than a
  resolver timeout, and the checker verifies at the end that the decoy received
  zero queries from Ze.

Ze's SPD catch-all DISCARD (`vpn ipsec unmatched discard`, the default) drops Ze's own
DNS query like any other clear traffic, so each scenario's `ze.conf` carries a
`policy lab-dns` bypass to `172.28.0.8/32` at order 1000 (and a `policy lab-dns-decoy`
bypass to `172.28.0.9/32` at order 1001 so any regression reading `/etc/resolv.conf`
reaches the decoy instead of being silently dropped), ahead of the tunnel's 2000. An
operator with a DNS-named peer writes the same entry for their resolver
(`docs/guide/ipsec.md`, "The catch-all entry").

| Scenario | Proves |
|----------|--------|
| `fqdn-remote-dynamic-local` | Ze writes `local-address auto` with no `interface` (the route-chosen source) and dials `vpn.example.net`. With DNS down, Ze logs `ike: connect cycle cannot start` naming the name and "does not resolve", logs it again (the retry), and charon parses no IKE_SA_INIT. Once `startDNS` runs, the SA establishes; charon's parsed IKE_SA_INIT request and its generated response both carry `N(NATD_S_IP)` and `N(NATD_D_IP)`; charon logs no NAT condition and Ze reports `nat-detected` false; charon received the request from 172.28.0.2 port 500, and the IKE SA sits on Ze's port 4500 (MOBIKE, RFC 4555); both ends hold the Child SA between 172.28.0.2 and 172.28.0.3, and traffic crosses it |
| `fqdn-remote-real-nat` | `real-nat-tunnel-control` with `remote-address vpn.example.net`, answered with strongSwan's public 172.28.0.7. charon logs "local host is behind NAT" and "remote host is behind NAT", Ze reports the NAT verdict, the IKE SA sits on Ze's public 172.28.0.6 port 4500, Ze's inbound state carries `encap type espinudp`, and ESP crosses the box in all four directions |

charon answers NAT detection only when the request carried both payloads (strongSwan
6.1.0 `src/libcharon/sa/ikev2/tasks/ike_natd.c` `build_r`: "if (this->src_seen &&
this->dst_seen)"), and it compares each received hash with the addresses it observed
(`process_payloads`), setting `COND_NAT_HERE` on a destination mismatch and
`COND_NAT_THERE` on a source mismatch, which `ike_sa.c` `set_condition` logs as the two
"behind NAT" lines. Before spec-home-cpe-4, Ze built the payloads and checked the reply
only when `remote-address` parsed as an IP, so a named remote sent none: the first
scenario goes red on the parsed request and the second on charon's NAT lines and Ze's
verdict.

<!-- source: internal/le/interoplab/ipsec/dns.go -- readDNSConfig, dnsPeerConfig, zeResolvConf, dnsmasqCommand, decoyDNSMasqCommand, startDNS, startDecoyDNS, requireDecoyUntouched, decoyLogVerdict, nslookupAnswers -->
<!-- source: internal/le/interoplab/ipsec/fqdn.go -- checkFQDNRemoteDynamicLocal, checkFQDNRemoteRealNAT, requireUnresolvedRetries, requireNATDetectionExchanged -->
<!-- source: internal/le/interoplab/ipsec/register_dns.go -- the dns image and both checkers -->
<!-- source: test/interop-ipsec/Dockerfile.dns -- dnsmasq -->

### IPv6 inside an IPv4 Child SA on an xfrm interface

`vti-ipv6-inner-ipv4-outer` is the home CPE's management path. Ze initiates over the
plain IPv4 lab pair with two `traffic-selector` entries, `0.0.0.0/0` and then `::/0`
on both sides, bound to `vti0` (`if-id 7`), with `fd00:db8:1::1/128` on `vti0` and a
static route for `fd00:db8:1::/112` through it. strongSwan's child config names
`::/0` alone, so it narrows the answer to `::/0 === ::/0`: strongSwan 6.1.0's
`traffic_selector_list.c` `select_` intersects each configured selector with each
received one, and `traffic_selector.c` `get_subset` answers NULL when the two types
differ. Ze's unconfigured wildcard over an IPv4 outer pair would be `0.0.0.0/0`
alone, which this child config cannot accept, so the established `::/0` child is
itself proof that the IPv6 entry reached the wire. Ze's esp-group sets `pfs enable`,
so strongSwan's `esp_proposals` name MODP_2048: the IKE_AUTH child carries no key
exchange either way, but the rekey below does, because strongSwan 6.1.0's
`child_create.c` `build_i` takes the child config's first key exchange method for a
CREATE_CHILD_SA, and Ze's `respondChildRekey` refuses an offer with no group while
PFS is on. With `aes256gcm16` alone the rekey drew `N(NO_PROP)`. The checker asserts:

| Step | State read | Fails when |
|------|------------|------------|
| Selectors | `swanctl --list-sas`, and the child of `show vpn ipsec \| json`, each waited for, because Ze lists its Child SA only once the XFRM install is done (`waitChildSelectors`, `waitZeSelectors`) | Either end holds anything but `::/0` on both halves, strongSwan holds an IPv4 selector, or Ze's child does not report `if-id` 7 |
| Policies | Ze's `ip xfrm policy`, the records on `if_id 0x7` other than `vti0`'s own final entry (`action block` at priority 4294967295, both families, `isInterfaceSPDCatchAll`) | They are not exactly one `::/0` policy for each of `out`, `in` and `fwd`; any other IPv4 policy on the if_id, a BLOCK at another priority included, is refused |
| States | Ze's `ip xfrm state`, the records on `if_id 0x7` | Fewer than two, or one without `flag af-unspec` (child 20's `XFRM_STATE_AF_UNSPEC`) |
| Datapath | `ip -6 route get fd00:db8:1::2` on Ze, a ping from `fd00:db8:1::1`, and the four directed ESP counters | The route does not leave through `vti0`, the ping loses anything, or any simplex SA did not count bytes |
| Rekey | The four rows above again after `swanctl --rekey --child ze-child` and a new SPI | Any of them fails |

The ping cannot pass outside the tunnel: `xfrmi_xmit2`
(`net/xfrm/xfrm_interface_core.c`) refuses a packet whose lookup returns no xfrm
state, so `vti0` has no clear exit. strongSwan's lab interface has IPv6 disabled on
the IPv4-only network, and its policy-based tunnel decapsulates onto that interface,
so the checker enables IPv6 there (`writesPeerSysctl`) and puts `fd00:db8:1::2` on
its loopback with a route through `eth0`. When the route or the ping fails, the
error carries both peers' kernel state (`vtiIPv6Evidence`): the ping repeated once
with its stderr, every XFRM policy rather than the `if_id 0x7` records alone,
`ip -s xfrm state`, `/proc/net/xfrm_stat`, IPv6 routes, rules and addresses, and
`disable_ipv6`. The full policy dump matters because the first output lookup
(`xfrm_lookup_route`, called from `ip6_dst_lookup_flow`) runs at `if_id` 0, before
the packet reaches `vti0`, so a policy bound to no interface decides first. The red walk reverts child 20's
`state.AFUnspec = true` in `xfrmStateFromParams`, rebuilds the Ze image, and must
fail at the state row and the ping.

<!-- source: internal/le/interoplab/ipsec/vtiipv6.go -- checkVTIIPv6InnerIPv4Outer, vtiIPv6PeerInner, requireIPv6PoliciesOnIfID, requireAFUnspecStates, vtiIPv6Evidence -->
<!-- source: test/interop-ipsec/scenarios/vti-ipv6-inner-ipv4-outer/swanctl.conf -- local_ts and remote_ts ::/0, esp_proposals -->
<!-- source: internal/component/ike/engine/rekey.go -- respondChildRekey -->

`vti-unmatched-discard-interface-spd` proves RFC 4301 Section 4.4.1's SPD selection
function and each XFRM interface SPD's own final entry under `unmatched discard`.
Ze binds one Child SA carrying 10.255.1.0/24 to 10.255.2.0/24 and fd00:db8:1::/64
to fd00:db8:2::/64 to `vti0` (if_id 7); strongSwan's child names the same pairs, so
`select_` (`traffic_selector_list.c`) answers them unchanged. The checker requires
IPv4 and IPv6 to cross the tunnel both ways, each Ze-initiated round trip counted
by all four simplex SAs: Linux looks Ze's packet up at if_id 0 first, where the
DISCARD catch-all would drop it, so only the selection entries hand it to `vti0`'s
SPD. It requires `vti0`'s SPD to hold exactly one BLOCK at priority 4294967295 in
and out for each family, and no fwd entry at its if_id: the XFRM backend closes fwd
with the namespace FWD default instead (`interfaceForwardDefault`), because an
explicit fwd entry there would decide a forwarded ICMP error before
`xfrm_in_fwd_icmp` reads its payload, and the default covers every if_id's fwd
lookup. So it also requires `ip xfrm policy getdefault` to print one `fwd: block`
line. Last it pings 10.255.9.1 and fd00:db8:9::1, which ze.conf
routes into `vti0` outside every selector: every echo must be lost, `vti0`'s
`tx_errors` must rise (`xfrmi_xmit` counts the failed lookup), and
`XfrmOutPolBlock` must rise, so the drop happened inside `vti0`'s SPD rather than
at if_id 0. The red walk rebuilds the Ze image without the exemptions
(`xfrmInterfaceExemptions` answering nothing) and must fail at the first ping.

`vti-ipv6-tunnel-source-no-cleartext-leak` proves the tunnel-source guard from the
WAN side. IPv6 is on for both lab interfaces because the scenario's lab network
carries the IPv6 /64 fd00:db8:a::/64 beside its IPv4 subnet (`networkIPv6` on its
`scenarioCheckers` entry, `leakWANLink`), the route the BGP lab takes for OSPFv3.
Docker disables IPv6 on `eth0` of a container on an IPv4-only network, and a
start-time `--sysctl net.ipv6.conf.all.disable_ipv6=0` did not undo it, so Ze
keeps a read-only `/proc/sys` and takes no `--sysctl`; Docker numbers the two
interfaces fd00:db8:a::2 and fd00:db8:a::3. strongSwan's checker still writes its
sysctls (`writesPeerSysctl`) for the tunnel side, and the checker reads
`disable_ipv6` back for Ze's `eth0` before counting. The checker gives strongSwan the WAN-only
destination 2001:db8:99::1 on `lo`, and routes it on Ze out of `eth0` through a
static neighbour with `vti0`'s address fd00:db8:1::1 as the preferred source. Its
observer is an `ip6tables` INPUT counter in strongSwan's namespace per source.
Before counting, it requires the leak path to exist: the if_id 0 source BYPASS for
fd00:db8:1::1, the guard's `ip -6 rule` from it, and the kernel choosing `eth0` and
fd00:db8:1::1 for the destination. A positive control, ICMPv6 from `eth0`'s own
address passed by the `wan-control` bypass, must reach the counter. Then echoes from
the tunnel address, socket-chosen (`ping -I`, steered by the rule) and
kernel-chosen (no source, dropped by the postrouting term), must leave the
counter at zero. The red walk rebuilds the Ze image with the source exemption
installed whether or not its guard holds (the `!guarded[source]` test in
`installXFRMInterfaceEntries` answering false) and with no guard installed, and must
fail at the zero count. Removing the guard alone is not that break: the source
exemption waits for its guard, so the leak path itself would be missing and the run
would stop at the leak-path check instead.

<!-- source: internal/le/interoplab/ipsec/vtispd.go -- checkVTIUnmatchedDiscardInterfaceSPD, spdDropsOutsideSelectors, requireInterfaceSPDCatchAll, requireForwardDefaultBlock, checkVTIIPv6TunnelSourceNoCleartextLeak, leakWANPath, leakPathExists, wanCounter -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- networkIPv6 -->
<!-- source: internal/le/interoplab/ipsec/vtispd.go -- leakWANLink -->
<!-- source: test/interop-ipsec/scenarios/vti-unmatched-discard-interface-spd/ze.conf -- unmatched discard, routes outside the selectors -->
<!-- source: test/interop-ipsec/scenarios/vti-ipv6-tunnel-source-no-cleartext-leak/ze.conf -- wan-control bypass -->

### IPsec virtual-IP leases

Two scenarios prove Ze as the IRAS of RFC 7296 Section 2.19: a strongSwan client
sends a CFG_REQUEST, and Ze answers with a lease from the `remote-access pool` its
peer's `virtual-ip-pool` names. Ze's inner address is 10.20.0.1 in both, and the
checker puts it on Ze's loopback.

| Scenario | Path | Proves |
|----------|------|--------|
| `virtual-ip-assignment` | EAP-MSCHAPv2, no NAT, `vips = 0.0.0.0` | charon reports an address inside 10.10.0.0/24, installed it, and narrowed its child to it. Ze's `show vpn ipsec` reports the same `virtual-ip`, and its Child SA's `ts-remote` is that address as a /32. Ze's kernel holds the /32 policy and no policy for the pool. charon wrote the pool's DNS server to `/etc/resolv.conf`. A ping from each end, from its inner address, moves ESP on all four simplex SAs |
| `virtual-ip-uniqueness` | PSK, two clients behind the NAT box, both `vips = 10.1.2.3` | RFC 3948 Section 5.1: the two leases differ, one of them is 10.1.2.3, and both sit in 10.1.2.0/24. Each Ze peer reports its own client's lease as `virtual-ip` and as `ts-remote`. Ze's kernel holds both /32 policies and no policy for the pool. A ping to each lease moves that client's four SAs and leaves the other client's outbound SA at Ze still |

The uniqueness scenario needs two client sources in one strongSwan container. The
checker adds 172.28.0.8/32 to strongSwan's `eth0` before connection `ze-b`
initiates. The scenario's `nat.conf` maps that address to 172.28.0.9 beside the two
usual rows, so it has three translations, which is the most `readNATConfig` accepts
(`natTranslationsMax`). Ze sees the clients at 172.28.0.7 and 172.28.0.9, one
respond peer each, both bound to one pool.

Both scenarios went red on 2026-10-26 with the lease substitution removed
(`substituteVirtualIP` in `internal/component/ike/engine/cp.go` returning its input,
applied through a `GOFLAGS=-overlay=` build so the shared tree stayed untouched),
and green again without it. In `virtual-ip-assignment` strongSwan still
established, held 10.10.0.1 and narrowed its own side to it, so every client-side
read passed. The failure was Ze's `ts-remote`, which named 10.10.0.0/24 where the
lease /32 was wanted. In `virtual-ip-uniqueness` the second client never got a
Child SA, because Ze could not install a second policy for 10.1.2.0/24 while
`swan-a` held one. That refusal is the Section 5.1 hazard itself.
<!-- source: internal/le/interoplab/ipsec/virtualip.go -- checkVirtualIPAssignment, checkVirtualIPUniqueness, requireZeLease, requireLeasePolicies, requireReturnTraffic -->
<!-- source: internal/le/interoplab/ipsec/nat.go -- natTranslationsMax -->

### IPsec inner-address uniqueness without a pool

`unbound-inner-address-uniqueness` is the same two-laptop figure of RFC 3948
Section 5.1 with no pool to make the addresses unique. Ze's two respond peers bind
no `virtual-ip-pool` and carry no `traffic-selector`, so each client chooses its
own inner selector. Both strongSwan connections propose `local_ts = 10.1.2.3/32`
with no `vips`; `ze-a` asks for `remote_ts = 10.20.0.1/32` and `ze-b` for
`remote_ts = 10.20.0.0/24`. The two pairs overlap without being equal, so the
dataplane's per-selector owner check, which keys on the exact selector, cannot
refuse the second, and only the cross-peer guard can. The NAT box and the second
client address are those of `virtual-ip-uniqueness`. The checker puts 10.1.2.3 on
strongSwan's loopback and 10.20.0.1 on Ze's, each with a route to the other.

| Step | Proves |
|------|--------|
| `ze-a` initiates | strongSwan's Child SA is INSTALLED, and Ze's kernel holds exactly one outbound ESP policy to 10.1.2.3/32, tunneled to 172.28.0.7 |
| `ze-b` initiates | Ze's kernel still holds exactly the one outbound policy to 10.1.2.3/32, the first client's |
| strongSwan's answer | strongSwan logs TS_UNACCEPTABLE and keeps IKE SA `ze-b` ESTABLISHED with no Child SA (RFC 7296 Sections 2.9 and 2.21.2) |
| Ze's view | `show vpn ipsec` reports `swan-a`'s Child SA with `ts-remote` 10.1.2.3/32 and `swan-b` established with no `child-sa` |
| Traffic | a ping from 10.1.2.3 to 10.20.0.1 moves ESP on all four simplex SAs of the first client |

The policy count reads `ip xfrm policy` one outbound policy at a time
(`innerOutPolicyTunnels`), because the selector-pair set the other checkers use
collapses two policies to one inner address into one entry.

The red run, on 2026-10-26: with the cross-peer guard reverted through a Go
overlay and the Ze image rebuilt, the scenario FAILS at the `ze-b` step with
"ze's kernel holds 2 outbound ESP policies to 10.1.2.3/32 (tunnels [172.28.0.9
172.28.0.7]), want exactly one". Ze accepts the second client's overlapping pair
and installs it beside the first, so a packet to 10.1.2.3 could leave through
either tunnel: the RFC 3948 Section 5.1 confusion itself. The kernel is judged
before the notify, so that is the failure the run reports.
<!-- source: internal/le/interoplab/ipsec/unbound_inner.go -- checkUnboundInnerAddressUniqueness, innerOutPolicyTunnels, requireOneInnerTunnel, requireZeRefusedSecond -->

### The strongSwan lab drop-in

Every scenario that starts a strongSwan peer mounts
`test/interop-ipsec/strongswan-lab.conf` read-only at
`/etc/strongswan.d/98-lab.conf`. It carries the charon settings the whole lab
needs, and today that is two: `charon.plugins.bypass-lan.load = no`, and a
stderr `filelog` with `flush_line = yes` at charon's default level.

charon loads `bypass-lan` by default, and that plugin installs a PASS shunt for
every locally attached subnet. This lab puts both containers on 172.28.0.0/24, so
the shunt covers the peer. Measured on 2026-08-30 in `psk-site-to-site`, the shunt
sits at priority 175423 against the Child SA policy's 399999, the lower number
wins, and every packet strongSwan sends to Ze leaves in the clear. A ping still
succeeds under that shunt, which is exactly why a lossless ping is necessary and
not sufficient evidence that a tunnel carried anything.

A scenario's own `strongswan.conf` still mounts at
`/etc/strongswan.d/99-interop.conf` and composes with the lab file. A scenario
MUST NOT set `bypass-lan` itself: `TestNoScenarioCarriesItsOwnBypassLanOverride`
(`test/interop-ipsec/parity_test.go`) refuses a second copy, because two files
setting one value is a disagreement with nothing to arbitrate it.

The logger exists because charon, with no logger configured, logs through a
default stdout logger opened without line flushing (strongSwan 6.1.0
`load_loggers`, `src/libcharon/daemon.c`), and stdio fully buffers stdout on the
pipe `docker logs` reads. A checker waiting for a charon line then waits on the
buffer rather than on the exchange. Each scenario that read charon's log used to
carry a private copy of this logger; `mtu-negotiated-transform`, which had none,
timed out in evidence-nightly run 41298258262 waiting for a
`selected proposal: ESP:` line the Child SA had already used. A scenario MUST NOT
set `flush_line` itself (`TestEveryStrongSwanPeerFlushesEachLogLine`); it MAY add
options to the same `stderr` logger, as `child-rekey-refused-keeps-the-sa` adds
its timestamps. The native MOBIKE lab composes the same two files, the scenario's
only when it exists (`writeSwanConfig`).
<!-- source: internal/le/interoplab/ipsec/ipsec.go -- prepareScenario mounts the lab drop-in -->
<!-- source: internal/le/interoplab/ipsec/mobike_netns_linux.go -- writeSwanConfig -->
<!-- source: test/interop-ipsec/strongswan-lab.conf -- the lab-wide charon settings -->

### AES CCM on the strongSwan peer

`ike-aes-ccm16` gives the IKE SA's Encrypted payload the transform RFC 5282
Section 7.2 numbers 16, AES CCM with a 16-octet ICV, and takes the Child SA to
AES GCM because Ze refuses AES CCM for ESP at config parse
(`ipsec.EncryptionImplementedESP`). The checker reads charon's own
`selected proposal: IKE:AES_CCM_16_256/` line, then Ze's `encryption` field, then
ESP in both directions, so the agreement on the Transform ID and the verification
of the encrypted ICV are separate observations.

The lab image carries that transform although `/usr/lib/ipsec/plugins` holds no
`libstrongswan-ccm.so`. `test/interop-ipsec/Dockerfile.strongswan` builds
strongSwan 6.1.0 from source with no `--enable-ccm`, so the standalone ccm
plugin is absent, and two other plugins register the algorithm instead: on an
x86-64 host `swanctl --list-algs` in the image answers `AES_CCM_16[aesni]`,
`AES_CCM_12[aesni]` and `AES_CCM_8[aesni]`, and with aesni not loaded it answers
`AES_CCM_16[openssl]`, `AES_CCM_12[openssl]` and `AES_CCM_8[openssl]` (measured
2026-10-22). The aesni plugin is built only on x86, because its sources need
`-maes`, `-mpclmul` and `-mssse3`, which gcc refuses on arm64; there openssl is
the only provider. The absent FILE is not an absent
capability, and a source build of the ccm plugin would add a second provider of
one algorithm and nothing else.
<!-- source: test/interop-ipsec/scenarios/ike-aes-ccm16/ -- the AES CCM fixtures -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkIKEAESCCM16 -->

### Integrity-only ESP on the strongSwan peer

`esp-integrity-only-null` negotiates the Child SA as ENCR_NULL with
HMAC-SHA2-256-128, the integrity-only ESP that RFC 4303 Section 1 requires to be
negotiable, over an ordinary AES GCM IKE SA (RFC 7296 Section 5 keeps ENCR_NULL
out of the IKE SA). Ze initiates and charon's `esp_proposals = null-sha256`
accepts nothing else. The checker reads charon's
`selected proposal: ESP:NULL/HMAC_SHA2_256_128/` line, then Ze's Child SA
`esp-encryption` field (`null`), then both kernels' SAs and ESP in both
directions. The ESP datapath is the Linux kernel's `ecb(cipher_null)` on both
ends, which needs `CONFIG_CRYPTO_NULL` on the Docker host kernel.

The lab-wide `strongswan-lab.conf` sends charon's log to stderr with
`flush_line = yes`, at the unchanged default level. StrongSwan's default
stdout logger can retain the selected ESP proposal in its buffer after the
Child SA is installed. The flushed logger makes that exact proposal observable
without changing the negotiation, kernel-state or received-traffic assertions.
<!-- source: test/interop-ipsec/scenarios/esp-integrity-only-null/ -- the integrity-only ESP fixtures -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkESPIntegrityOnlyNull -->

### RFC 4739 multiple authentication on the strongSwan peer

`multiple-auth-ze-initiator` and `multiple-auth-ze-responder` run a second
authentication round in each direction inside one IKE_AUTH phase. strongSwan
takes its rounds from `local-2` and `remote-2`, and charon announces the
extension by default (`ike_auth.c` `multiple_auth_enabled`). Ze takes them from
`authentication second-round local` and `remote`.

| Scenario | Ze role | Round 1 | Round 2 |
|----------|---------|---------|---------|
| `multiple-auth-ze-initiator` | initiator | X.509 both ways (`client.pem`, `server.pem`) | pre-shared key both ways, `ze-user.example.com` and `swan-user.example.com` |
| `multiple-auth-ze-responder` | responder | X.509 both ways (`server.pem`, `client.pem`) | pre-shared key both ways, `swan-user.example.com` and `ze-user.example.com` |

A tunnel coming up does not show that a second round ran, so each checker also
reads both sides' logs. charon logs `authentication of '<id>' with pre-shared
key successful` (`psk_authenticator.c`) for each of Ze's rounds it verifies,
and Ze logs `ike: second authentication round verified` with the `peer` and
`id` attributes on one line. Every round-2 identity is one that round 1 does
not use, so the identity says which round a line belongs to.

The round-2 identities are FQDNs. Ze sends any identity that is not an address
literal as ID_FQDN (`encodeIKEID`), while charon reads `user@domain` as
ID_RFC822_ADDR, and the two types never match. charon matches a pre-shared key
against an unordered list of owner identities (`mem_cred.c`), so the
scenarios use one round-2 secret for both directions.

Two charon policies shape the responder scenario. charon's initiator runs the
strict check of every configured remote round as soon as its current local
round is a pre-shared key (`ike_auth.c` `require_strict`), so a strongSwan
initiator whose round 1 is a PSK refuses a responder's first IKE_AUTH response
with "insufficient authentication rounds" before the responder's second round
can come; strongSwan's round 1 is therefore a certificate. And charon counts a
configured round as done when a completed round complies with it
(`do_another_auth`), so a `local-2` identical to `local` is never sent, which
is why strongSwan's second round is a pre-shared key rather than `server.pem`
again. Ze's x509 second round is proven Ze to Ze
(`TestRFC4739ZeToZeTwoRoundsEachWay`).

Each scenario was walked red: with `multipleAuthRequestNotifies`,
`settleAnotherAuth` and `moreAuthRounds` reverted through an overlay, charon
refuses the Ze initiator's single round ("insufficient authentication rounds"),
and the Ze responder establishes after one round while charon still owes its
second, so the strongSwan SA never comes up. Both scenarios set
`send_cert = always`, and both flush charon's log to stderr the way
`esp-integrity-only-null` does.
<!-- source: test/interop-ipsec/scenarios/multiple-auth-ze-initiator/ -- the Ze-initiator fixtures -->
<!-- source: test/interop-ipsec/scenarios/multiple-auth-ze-responder/ -- the Ze-responder fixtures -->
<!-- source: internal/le/interoplab/ipsec/multiauth.go -- checkMultipleAuthZeInitiator, checkMultipleAuthZeResponder -->

### Legacy signature methods against a strongSwan without RFC 7427

The five `x509-legacy-*` scenarios set
`charon.signature_authentication = no`, so strongSwan 6.1.0 neither sends
SIGNATURE_HASH_ALGORITHMS nor reads Ze's (`ike_init.c`). Ze then receives no
notify, as initiator or as responder, RFC 7427 Section 3 leaves it no method 14, and it must
sign with its key's legacy method (RFC 8247 Section 3.1). charon signs its own
AUTH the same way (`pubkey_authenticator.c` `build`).

| Scenario | Keys on both sides | Method each side sends | PKI |
|----------|--------------------|------------------------|-----|
| `x509-legacy-rsa-signature` | RSA 2048 | 1, RSASSA-PKCS1-v1_5 over SHA-1 | the scenario's `pki/` |
| `x509-legacy-ecdsa-p256-signature` | ECDSA P-256 | 9, ECDSA-256 | the shared lab PKI |
| `x509-legacy-ecdsa-p384-signature` | ECDSA P-384 | 10, ECDSA-384 | the scenario's `pki/` |
| `x509-legacy-ecdsa-p521-signature` | ECDSA P-521 | 11, ECDSA-521 | the scenario's `pki/` |
| `x509-legacy-rsa-signature-ze-responder` | RSA 2048, strongSwan initiates | 1, RSASSA-PKCS1-v1_5 over SHA-1 | the scenario's `pki/` |

Ze initiates in the first four and responds in the last. Each scenario's own
`pki/` holds leaf certificates issued by the shared lab CA.
The checker requires the IKE and Child SAs, both kernels' ESP states and
traffic both ways, then charon's two log lines: `authentication of
'ze-test-client' with <method> successful` for Ze's AUTH, and
`authentication of '172.28.0.3' (myself) with <method> successful` for its own,
which Ze verified before installing the Child SA. charon names a method 14 AUTH
by signature scheme rather than by method, so a Ze that sent method 14 fails the
first line.

Each scenario was walked red on 2026-10-31: with `computeX509Auth` reverted to
refusing when no notify arrived, the rebuilt Ze logs `ike: build IKE_AUTH
failed` and the strongSwan SA never comes up. The RSA scenario was also walked
red with `verifyLegacyRSAAuth` reverted to SHA-256 only: Ze then refuses
charon's SHA-1 method 1 AUTH.
<!-- source: test/interop-ipsec/scenarios/x509-legacy-rsa-signature/ -- the method 1 fixtures -->
<!-- source: test/interop-ipsec/scenarios/x509-legacy-ecdsa-p256-signature/ -- the method 9 fixtures -->
<!-- source: internal/le/interoplab/ipsec/legacysig.go -- checkLegacySignature -->

### Ed25519 signatures against strongSwan (RFC 8420)

Two scenarios run with RFC 7427 left on, so both sides send
SIGNATURE_HASH_ALGORITHMS. strongSwan 6.1.0 announces Identity (5) because its
openssl and curve25519 plugins each register an Identity hasher (`ike_init.c`
`send_supported_hash_algorithms`), and Ze announces it in every IKE_SA_INIT.
Each scenario's `pki/` holds one Ed25519 leaf issued by the shared lab P-256 CA,
beside copies of the shared CA and of the other side's P-256 leaf.

| Scenario | Ze's key | strongSwan's key | Who initiates | charon line the checker requires |
|----------|----------|------------------|---------------|----------------------------------|
| `x509-ed25519-ze-initiator` | Ed25519 (`client.pem`) | P-256 (`server.pem`) | Ze | `authentication of 'ze-test-client' with ED25519 successful` |
| `x509-ed25519-ze-responder` | P-256 (`client.pem`) | Ed25519 (`server.pem`) | strongSwan | `authentication of '172.28.0.3' (myself) with ED25519 successful` |

Both checkers first require the IKE and Child SAs, both kernels' ESP states and
traffic both ways. charon names a method 14 AUTH by its signature scheme
(`pubkey_authenticator.c`: `process` logs the scheme it verified, `build` the
scheme it signed with). In the initiator scenario the line is charon's proof
that it verified Ze's Ed25519 signature. In the responder scenario it proves
charon sent an Ed25519 AUTH, which it can only do when Ze announced Identity,
and Ze installs the Child SA only after verifying that AUTH.

Not yet walked red. The break for the initiator scenario makes
`chooseEd25519Signature` refuse as if the peer had not announced Identity: Ze
then fails to build IKE_AUTH and no SA comes up. The break for the responder
scenario makes `verifyEd25519` refuse every signature: Ze answers
AUTHENTICATION_FAILED and no Child SA is installed.
<!-- source: internal/le/interoplab/ipsec/eddsa.go -- checkEd25519ZeSigns, checkEd25519ZeVerifies -->
<!-- source: test/interop-ipsec/scenarios/x509-ed25519-ze-initiator/ -- the Ed25519 initiator fixtures -->

### Ed448 signatures against strongSwan (RFC 8420)

The Ed448 twins of the two Ed25519 scenarios. strongSwan 6.1.0's openssl plugin
provides Ed448 private and public keys, `PRIVKEY_SIGN` and `PUBKEY_VERIFY` for
`SIGN_ED448`, and the Identity hasher (`openssl_plugin.c`, under OpenSSL 1.1.1 or
later), and the lab image builds with `--enable-openssl`. The Ed448 leaves were
minted with `openssl genpkey -algorithm ed448` and issued by the shared lab P-256
CA. `crypto/x509` parses such a leaf without reading its key, and Ze reads the key
from the raw SubjectPublicKeyInfo.

| Scenario | Ze's key | strongSwan's key | Who initiates | What the checker requires |
|----------|----------|------------------|---------------|---------------------------|
| `x509-ed448-ze-initiator` | Ed448 (`client.pem`) | P-256 (`server.pem`) | Ze | `authentication of 'ze-test-client' with ED448 successful` |
| `x509-ed448-ze-responder` | P-256 (`client.pem`) | Ed448 (`server.pem`), then Ed448 (`server-untrusted.pem`) | strongSwan | `authentication of '172.28.0.3' (myself) with ED448 successful` for `ze`; for `untrusted`, charon's `received AUTHENTICATION_FAILED notify error`, Ze's `ike: initiator AUTH verification failed` with `peer=swan` and `certificate signed by unknown authority`, and no new ESP state on Ze |

The responder scenario's second connection, `untrusted`, carries the same
identity with an Ed448 leaf from `untrusted-ca.example.net`
(`pki/untrusted-ca.pem`), a CA Ze does not hold. The lab mounts
`server-untrusted.pem` and `server-untrusted-key.pem` into strongSwan when a
scenario's `pki/` carries them. The checker initiates `untrusted` only after the
trusted tunnel carries traffic.

Not yet walked red. The break for the initiator scenario makes
`chooseEd448Signature` refuse as if the peer had not announced Identity. The
break for the responder scenario makes `verifyEd448` refuse every signature,
which takes the trusted tunnel down. The break for the untrusted half makes
`getRemoteCert` skip its `cert.Verify` chain check: `untrusted` then
establishes, and Ze logs no refusal.
<!-- source: internal/le/interoplab/ipsec/eddsa.go -- checkEd448ZeSigns, checkEd448ZeVerifies -->
<!-- source: internal/le/interoplab/ipsec/ipsec.go -- the optional server-untrusted mounts -->
<!-- source: test/interop-ipsec/scenarios/x509-ed448-ze-responder/ -- the Ed448 responder fixtures -->

### Peer certificate revocation and purpose (RFC 5280, RFC 4945)

Four scenarios, two pairs. Ze initiates with the lab P-256 leaf
(`client.pem`) and checks the certificate strongSwan presents with
`send_cert = always`. The two scenarios of a pair differ by one file in `pki/`,
so that file is the only possible cause when one is refused and the other
establishes.

| Scenario | The file that differs | Expected |
|----------|-----------------------|----------|
| `x509-crl-revoked-peer-ze-initiator` | `pki/ca-crl.pem`, the `crl` of Ze's `pki ca test-ca`, lists the serial number of strongSwan's `server.pem` | refused, `was revoked by` |
| `x509-crl-unrevoked-peer-ze-initiator` | the same list, revoking nothing | established |
| `x509-eku-server-auth-only-refused-ze-initiator` | `pki/server.pem` carries extendedKeyUsage serverAuth alone | refused, `extended key usage` |
| `x509-eku-ipsec-ike-ze-initiator` | `pki/server.pem` carries extendedKeyUsage id-kp-ipsecIKE | established |

The two `server.pem` files of the purpose pair have the key, subject and
subjectAltName of the lab `server.pem`, no keyUsage, and the lab CA as issuer.
openssl issued them: strongSwan's `pki --issue` cannot write id-kp-ipsecIKE,
because `x509_generate_eku_extension` (`x509_cert.c`) knows only serverAuth,
clientAuth, iKEIntermediate, ocspSigning and msSmartcardLogon. charon does not
judge the purpose of its own certificate: `pubkey_authenticator.c` checks
keyUsage only in `process`, for the peer's AUTH (`is_compliant_cert`).

A refusal leaves strongSwan's SA in place. Ze sends no notification for a
responder AUTH it refuses on the first round, and charon's responder holds an
ESTABLISHED IKE SA from the moment it answered. So the refusing checker asserts
nothing about strongSwan's SA list or kernel. It requires Ze's
`ike: remote AUTH verification failed` line for `peer=swan` carrying the cause,
charon's two `pubkey_authenticator.c` lines that show it verified Ze's AUTH and
signed its own with the certificate under test, and no ESP state on Ze. The
accepting checker requires Ze's ESP state and traffic both ways, which only an
accepting Ze produces: the strongSwan SA alone would also be there after a
refusal.

The red run, on 2026-11-10, after fbdd9a82e7: with an early `return nil` at
the top of `checkIKEPurpose` and of `checkPeerChainRevocation`
(`internal/component/ike/engine/remote_cert_checks.go`) and the Ze image
rebuilt, both refusing scenarios FAIL with "ze did not refuse strongSwan's
certificate: wait for ze log \"ike: remote AUTH verification failed\" timed out
before the peer became ready": Ze established with the revoked certificate and
with the serverAuth-only one. With the file restored byte-exact both pass
again, and both accepting twins pass throughout.
<!-- source: internal/le/interoplab/ipsec/certpolicy.go -- checkPeerCertificateRefused, checkPeerCertificateAccepted -->
<!-- source: test/interop-ipsec/scenarios/x509-crl-revoked-peer-ze-initiator/ -- the revocation fixtures -->
<!-- source: test/interop-ipsec/scenarios/x509-eku-server-auth-only-refused-ze-initiator/ -- the purpose fixtures -->

### ESP transform kernel proof

`esp-aes-cbc-sha256`, `esp-chacha20poly1305` and `esp-3des-sha1` offer one
ESP combination to strongSwan. `checkESPKernel` requires the negotiated
encryption and both kernels' installed transforms in both directions, then
lossless traffic and increasing receiver counters. The IKE SA stays on
AES-GCM/SHA256; the legacy 3DES/SHA1 choice applies only to ESP.

`test deployment vpn-kernel` selects these scenarios alongside the
existing GCM and NULL scenarios, then runs the WireGuard kernel proof.
`test qemu vpn-kernel` supplies the disposable Ze-system guest.
The external scenarios exercise Ze-initiator establishment and bidirectional
traffic, not both roles' rekey exchanges.
Cleanup is part of the verdict: a scenario or image cleanup failure makes the
VPN proof fail even when traffic passed. The report keeps the original Docker
cleanup error beside that failure, rather than reporting traffic as a clean pass.
<!-- source: internal/le/interoplab/ipsec/vpnproof.go -- checkESPKernel -->
<!-- source: internal/le/test/deployment/vpnproof.go -- runVPNKernelAt -->

### Extended Sequence Numbers (ESN) against strongSwan

Five strongSwan 6.1.0 scenarios cover Transform Type 5 (ESN) negotiation and
dataplane enforcement.

| Scenario | Role and config | What it proves |
|---|---|---|
| `esn-extended-only-refused` | Ze default (`esn` omitted/`disabled`) against strongSwan `esn` only | Default Ze refuses ESN-only peers (RFC 7296 Section 2.7). |
| `esn-both-offered` | strongSwan offers `esn-noesn` against Ze default (`disabled`) | Default Ze selects No-ESN when the peer offers both. |
| `esn-required-strongswan` | Ze starts with `esn required` against strongSwan `aes256gcm16-esn` | Negotiates ESN (`1`), installs bidirectional XFRM `flag esn`, and passes encrypted traffic. |
| `esn-optional-fallback` | Ze starts with `esn optional` (`[0, 1]`) against strongSwan `aes256gcm16-noesn` | Negotiates No-ESN (`0`), omits XFRM `flag esn`, and passes encrypted traffic. |
| `esn-optional-prefer-strongswan` | strongSwan starts with `aes256gcm16-esn-noesn` against Ze responder `esn optional` | Ze prefers ESN (`1`), installs bidirectional XFRM `flag esn`, and passes encrypted traffic. |

The three new checkers in `internal/le/interoplab/ipsec/esn.go` verify
bidirectional `ip xfrm state` `flag esn` state on both peers and the strongSwan
`swanctl --list-sas` `ESN` token. They also verify bidirectional encrypted ESP
traffic and live `show vpn ipsec` and `show vpn ipsec dataplane sa` `esn`
readback.
<!-- source: internal/le/interoplab/ipsec/checkers.go -- scenarioCheckers -->
<!-- source: internal/le/interoplab/ipsec/esn.go -- checkESNRequiredStrongSwan, checkESNOptionalFallback, checkESNOptionalPreferStrongSwan -->
<!-- source: test/interop-ipsec/scenarios/esn-required-strongswan/ -- Ze esn required against strongSwan -->
<!-- source: test/interop-ipsec/scenarios/esn-optional-fallback/ -- Ze esn optional fallback to no-ESN -->
<!-- source: test/interop-ipsec/scenarios/esn-optional-prefer-strongswan/ -- Ze esn optional responder prefers ESN -->

### L2TP and PPPoE lifecycle fault scenarios

`l2tp-unknown-mandatory-avp-xl2tpd` relays xl2tpd's exchange without
originating messages. An unknown optional AVP on SCCCN must permit PPP traffic.
The relay then appends the same AVP with M=1 to a real HELLO. The checker
requires a matching StopCCN with Result Code 2 and Error Code 8, route
withdrawal and removal of both peers' PPP and kernel tunnel state.
The native log retains the original and forwarded control datagrams.
The native scenario passed, failed when a private build omitted HELLO AVP
validation (no matching StopCCN 2/8), then passed after a normal rebuild.
<!-- source: internal/le/interoplab/l2tp/mandatory_avp.go -- checkUnknownMandatoryAVP -->
<!-- source: internal/le/interoplab/l2tp/avprelay/main.go -- run, inject -->

`ppp-code-reject-xl2tpd` puts the same relay between xl2tpd and Ze, and it was
the first scenario where the relay originates frames; `lcp-restart-timer-pppd`
and the three NCP lifetime scenarios below do too. No lab peer sends a PPP
Code it does not know, so the relay injects them on the live L2TP session,
and only after the checker creates `/run/code-reject` once PPP traffic has
flowed. The next data message from the LAC is the trigger: the relay
forwards it, then sends Ze four PPP packets behind a copy of its L2TP header,
so they carry the live tunnel and session IDs. Two are LCP packets with Code
99 and two are IPCP packets with Code 12, all four with Identifier 0x42 and
204 octets long, against the MRU of 128 that pppd requests (`mru 128`). The
relay refuses a data header carrying Ns and Nr, because a frame it injected
would break the sequence. From the marker on, it logs every data datagram in
both directions, unfiltered, and the checker refuses one it cannot read, so a
frame the log holds is never passed over. The checker decodes the probes and
Ze's answers from that log. It requires two LCP Code-Rejects and two IPCP
Code-Rejects, the two of each protocol with different Identifiers (RFC 1661
Section 5.6: "The Identifier field MUST be changed for each Code-Reject
sent."). The IPCP probes reach Ze on its PPP unit descriptor, not the
channel: once NCP is up Ze connects the PPP channel to its unit, and Linux's
`ppp_input` then queues an IPCP frame on the unit, so the IPCP answers prove
Ze reads that descriptor.
Each Code-Reject must have an Information field of at most 128 octets,
and its Rejected-Packet must be the start of the probe, with the probe's Code, Identifier and Length unchanged (RFC 1661 Section 5.6: "The
Rejected-Packet MUST be truncated to comply with the peer's established
MRU."). The session must survive: a ping still crosses it, both PPP
interfaces are the ones from before the probes, and neither peer sends an LCP
or IPCP Configure or Terminate packet afterwards. Last, the checker creates
`/run/ipcp-terminate`, the relay sends one IPCP Terminate-Request with
Identifier 0x5a on the next LAC datagram, and Ze must answer with an IPCP
Terminate-Ack carrying 0x5a (RFC 1661 Section 5.5: "Upon reception of a
Terminate-Request, a Terminate-Ack MUST be transmitted."). That takes IPCP
out of Opened, so it runs after every assertion that needs IPCP Opened. It
does not end IPCP: pppd never asked to terminate, so Ze's Terminate-Ack
reaches its Opened IPCP, and pppd 2.5.5 `fsm_rtermack` (`pppd/fsm.c`),
`case OPENED:`, runs the down callback, sends a new Configure-Request and
enters Req-Sent. Ze withdraws the IPv4 family on the Terminate-Request and
holds IPCP in Stopping for one Restart time, so the checker polls Ze's
`pppN` from the trigger on, every 100 ms, until its IPv4 address is gone
while the interface stays (assertion 9). It then requires, after the
Terminate-Ack, an IPCP Configure-Ack from each side on the wire, Ze's
address and peer back on the same `pppN`, both peers still on their PPP
interfaces from before, and a ping across the session (assertion 10). The
full-session framing check (assertion 7) runs last, over that longer
capture.
<!-- source: internal/le/interoplab/l2tp/ppp_code_reject.go -- checkPPPCodeReject -->
<!-- source: internal/le/interoplab/l2tp/ppp_ipcp_reopen.go -- waitIPv4Withdrawn, ipcpReopened, waitIPv4Reinstalled -->
<!-- source: internal/le/interoplab/l2tp/avprelay/pppinject.go -- relayData, codeRejectFrames -->

Three scenarios prove the independent lifetime of IPCP and IPv6CP against
pppd 2.5.5 on Ze's IPv4-only pool, the only pool Ze ships, so Ze's own IPv6CP
never starts in any of them and pppd's is answered with an LCP Protocol-Reject
naming 0x8057. Each reads the relay's complete capture: every normal data
datagram of both directions carries a consecutive `data_ordinal` from one, and
the reader refuses a gap or a missing prefix, so an assertion that something
was not sent never reads a truncated log as silence. The IPCP Terminate-Request
(`/run/ipcp-terminate`) and the CCP Configure-Request (`/run/ccp-configure-request`)
markers each inject once per relay on the next LAC datagram, and neither needs
the Code-Reject marker.

- `l2tp-lns-pppd-ipv6cp-rejected-by-lns` runs stock pppd, which offers IPv6CP
  (`ipv6cp_protent` `enabled_flag` 1). Ze Protocol-Rejects it, pppd sends no
  IPv6CP after (`ipv6cp_protrej` calls `fsm_lowerdown`, and no `np_finished`
  follows), and IPv4 still carries a ping past `ncp timeout`. The relay then
  injects one CCP Configure-Request (Protocol 0x80fd, Code 1, Identifier
  0x3c, no option); Ze runs no CCP and answers with an LCP Protocol-Reject
  naming 0x80fd whose Rejected-Information is that packet. It is goal
  evidence, passing before and after the lifetime work, and owes no revert
  walk.
- `l2tp-lns-pppd-noip-rejects-ipcp` runs pppd `noip`, so pppd answers Ze's
  IPCP with an LCP Protocol-Reject naming 0x8021 and keeps the link for its
  IPv6CP (`continue_networks` counts it in `num_np_open`). Ze must send no
  IPCP after that reject (RFC 1661 Section 5.7: "Upon reception of a
  Protocol-Reject, the implementation MUST stop sending packets of the
  indicated protocol at the earliest opportunity."), log no `PPP session up`,
  send no LCP Terminate-Request, and end the call with a CDN when the no-NCP
  bound expires. Its `ncp timeout` (8 s) exceeds several `lcp restart-timer`
  periods (2 s), so a Ze that ignored the reject retransmits IPCP before the
  session ends, and removing the dispatch (`receiveProtocolReject`) turns the
  no-IPCP-after assertion red.
- `l2tp-lns-pppd-ipcp-terminate-redistribute` is the one topology with both
  the relay and FRR: xl2tpd dials the relay on `172.29.0.4`, and FRR moves to
  `172.29.0.6` (`relayFRRHost`), where the scenario's `frr.conf` and
  `ze.conf` place it. After the relay injects the IPCP Terminate-Request, the
  address leaves Ze's `pppN` and FRR loses the subscriber `/32`, polled every
  250 ms inside the one Restart time Ze holds IPCP in Stopping; pppd
  renegotiates (`fsm_rtermack`, `case OPENED:`), and the address, the `/32` and
  traffic return. Past `ncp timeout` from the trigger no CDN follows, because
  the reopen cancelled the no-NCP bound. The timers keep that order: Ze
  ignores pppd's Configure-Requests until Stopped, so the reopen waits up to
  pppd's 3 s retransmission after the 10 s Restart time, and `ncp timeout` 20 s
  exceeds both. Removing the release event (`publishNCPRelease`) leaves the
  `/32` in FRR and turns phase A red.
<!-- source: internal/le/interoplab/l2tp/ncp_lifetime.go -- checkIPv6CPRejectedByLNS, checkNoIPRejectsIPCP, checkIPCPTerminateRedistribute, sessionPPPFrames -->
<!-- source: internal/le/interoplab/l2tp/avprelay/pppinject.go -- injectCCP, injectTerminate -->
<!-- source: internal/le/interoplab/l2tp/l2tp.go -- prepareScenario, standardImageBuilds -->

`pppoe-chap-rechallenge-ze-client` observes two accel-ppp reauthentication
exchanges after working IPCP traffic, checks each CHAP Response's Identifier
and digest, and requires the session and connectivity to survive.
`pppoe-peer-terminate-ze-ac` lets pppd originate LCP termination while
filtering its outgoing PADT. Ze must send the correlated Terminate-Ack and
its own delayed PADT, remove the session and release its kernel PPP state.
Both scenarios passed, failed under isolated producer breaks, then passed after
normal rebuilds. Removing network-phase CHAP handling left repeated Challenges
unanswered; removing the Stopped lower-layer notification left no Ze PADT despite
the peer's correlated Terminate-Request and Terminate-Ack. Shared product sources
were not changed by these private build overlays.
<!-- source: internal/le/interoplab/pppoe/check_lifecycle.go -- checkCHAPRechallenge, checkPeerTerminate -->
<!-- source: internal/le/interoplab/pppoe/check_lifecycle_wire.go -- rechallengeEvidence, terminateEvidence -->

### PPPoE accounting against FreeRADIUS

`pppoe-accounting-freeradius` is the PPPoE suite's one three-peer scenario.
Ze is the access concentrator. pppd 2.5.5 (the `ze-pppoe-client` image) dials
it with CHAP, and FreeRADIUS 3.2.10 checks the CHAP Response and records
accounting. The scenario's `ze.conf` sets `nas-identifier bng1`,
`nas-port-id-format "{nas-id}:{tunnel-id}.{session-id}"` and
`acct-interval 60`, the floor RFC 2869 Section 5.16 allows. Ze's `eth0`
carries no unit, so Ze keeps the address Docker gave it and reaches the server
at 172.30.0.3 over the same link the PPPoE frames use.

The scenario carries its own FreeRADIUS files. Its users file answers alice
with two Class attributes, the second holding NUL, 0xff, DEL and 0x80. Two
detail instances write two files: `ze_auth_detail` runs first in `authorize`
and records each Access-Request as Ze sent it, and `ze_detail` records each
Accounting-Request. The suite pulls the FreeRADIUS image only when a selected
scenario plans a peer that uses it (`plannedImages`).

The checker dials and reads the PPPoE session ID from `show pppoe session`.
It then waits for the Start and sends ten 1000-octet Echo-Requests, waits for
the first Interim-Update and sends ten more. Last, it ends pppd with SIGTERM.
pppd's `handle_events` turns the signal into `lcp_close(0, "User request")`,
and the rp-pppoe plugin's `PPPOEDisconnectDevice` sends PADT. Once the Stop
has arrived, `judgeAccounting` requires all of the following:

- the records are exactly one Start, at least one Interim-Update and one Stop,
  in that order, under one Acct-Session-Id that opens with
  `<eth0 ifindex>-<session ID>-`
- every record carries NAS-Port and NAS-Port-Id `bng1:<ifindex>.<session ID>`,
  equal to those of the Access-Request
- every record carries the client's `eth0` MAC as Calling-Station-Id and both
  Class values in the Access-Accept's order
- no record carries a Gigawords attribute, because no count reaches 2^32
- the Start carries no counter, and each later record carries all four,
  cumulatively
- the first Interim-Update counts at least one round of Echo traffic in each
  direction and the Stop two, each within ten packets of slack
- the Stop carries Acct-Terminate-Cause `User-Request`

The checker reads the detail files in the format of rlm_detail at 3.2.10.
`detail_do` writes a header line, then one tab-indented `Name = value` line
per attribute through `vp_print`, then a Timestamp and a blank line.
`value_data_prints` quotes strings, prints integers by their VALUE names and
prints octets as `0x` followed by hex. `mod_authorize` logs the request with a
`Packet-Type` line, and `mod_accounting` logs it in compatibility mode,
without one. `TestJudgeAccountingFreeRADIUSDetail` judges the checker on
detail text in that format. The forced red for the scenario is the removal of
the counter source PPPoE registers under `subscriber.AccessPPPoE`. Not yet run.
<!-- source: internal/le/interoplab/pppoe/accounting_freeradius.go -- accountingPlan, accountingServerPeer, checkPPPoEAccountingFreeRADIUS -->
<!-- source: internal/le/interoplab/pppoe/accounting_freeradius_judge.go -- parseDetailRecords, judgeAccounting -->
<!-- source: internal/le/interoplab/pppoe/register_accounting_freeradius.go -- the scenario's registration -->
<!-- source: internal/le/interoplab/pppoe/pppoe.go -- plannedImages -->

### The FreeRADIUS admin-login suite

`internal/le/interoplab/radius/` runs ze's operator login against a real
FreeRADIUS server at a pinned tag, pulled through `ImageBuild{Pull: true}`. It
exists because every other RADIUS proof ze holds runs against a mock ze wrote:
`test/plugin/aaa-radius-admin.ci` drives `internal/test/mock/radius/radius.go`,
and the L2TP lab's peer is `internal/le/interoplab/l2tp/radiusmock/`, which is
ze's own Go program in a container. A mock built beside ze's encoder agrees with
ze by construction, and ze now computes a CHAP digest a server must reproduce
from its own stored password. Only a server ze did not write can disagree.

It is its own suite rather than four more L2TP scenarios. The L2TP lab probes
for the `l2tp_ppp` or `pppol2tp` kernel module and refuses to run without it,
which is correct for a suite that carries PPP sessions. Admin login is ze's SSH
listener, a UDP socket and a RADIUS server, so this lab declares no preflight
beyond its own ze cross-compile, mounts no module tree, asks for no capability
and runs nothing privileged. `TestSuiteNeedsNoKernelModule` holds that. The
Docker host kernel check still applies: it is a rule about the host, so a
kernel without PPPoL2TP refuses this suite as it refuses every other.

Every checker reads BOTH sides. Ze's log saying `source=radius` is not enough on
its own, because a login the local bcrypt backend satisfied produces a line of
the same shape and no server traffic at all. The lab therefore mounts a
`linelog` module at `/etc/raddb/mods-enabled/ze_request_log` that writes one
line per answered request to `/var/log/freeradius/ze-request.log`, carrying the
verdict, the User-Name, the PRESENCE of a User-Password, of a CHAP-Password and
of an EAP-Message, and the NAS-Identifier. Presence and not value: a fixture
must not put a password or a digest in a log file. `parseServerRecord` refuses a
line missing any of the six fields, so a truncated or reformatted line is never
read as a partial verdict.

An EAP login is several requests and FreeRADIUS runs no `post-auth` section for
an Access-Challenge, so the reply that asked the question records nothing. A
second module, `ze_state_echo_log`, is called from `authorize` on a request
carrying both an EAP-Message and a State, and writes `verdict=state-echo`. That
is the server's own evidence that ze returned the State unmodified, which
RFC 2865 Section 5.24 requires, and that the login was a conversation rather
than one request.

| Scenario | Ze's side | The server's side |
|----------|-----------|-------------------|
| `radius-admin-pap-freeradius` | An operator logs in over ze's real SSH listener, ze's log says `source=radius`, the Filter-Id profile denies `show bgp`, and the local account's own password is refused | `verdict=accept` with a User-Password present, a CHAP-Password absent and ze's NAS-Identifier, then `verdict=reject` for the wrong password |
| `radius-admin-chap-freeradius` | The same, with `auth-method chap` against a `Cleartext-Password` entry | `verdict=accept` with a CHAP-Password present and NO User-Password beside it, which is what RFC 2865 Section 4.1 demands of an Access-Request |
| `radius-admin-chap-hashed-freeradius` | The CHAP login is REFUSED, and ze authenticates the user through no backend at all | A `radclient` probe first proves the same entry accepts the same password over PAP, then `verdict=reject` for the CHAP request |
| `radius-admin-eap-freeradius` | The same, with `auth-method eap-mschapv2`. Ze answers the EAP conversation itself from the operator's password, Naks the server's MD5-Challenge toward MSCHAPv2, and returns the State on every later round | `verdict=state-echo` for at least one round carrying the State the server issued, then `verdict=accept`, both with an EAP-Message present and NEITHER password attribute beside it |
| `radius-admin-eap-unsigned-freeradius` | On a server row with `require-message-authenticator false`, so the BlastRADIUS presence check stays out of the way and the RFC 3579 check is the one that runs: the EAP login through the relay twice. With the relay passing the answers, the login completes and `ze_radius_unsigned_eap_discards_total` reads 0. With the relay removing the Message-Authenticator, the login fails, ze logs `radius: discarding the answer` with the RFC 3579 Section 3.1 reason, and the counter is above 0 | `verdict=state-echo` and `verdict=accept` for the passed login. The relay's own log records each answer it carried: an Access-Accept with the signature `present`, then an Access-Challenge with an EAP-Message and the signature `stripped` |
| `radius-admin-pap-unsigned-freeradius` | BlastRADIUS (CVE-2024-3596) on a default server row: the PAP login through the relay twice. With the relay passing the signed Access-Accept, the login completes. With the relay removing its Message-Authenticator, the login fails, ze logs `radius: discarding an answer without Message-Authenticator`, `ze_radius_unsigned_response_discards_total` is above 0, and the RADIUS login count does not move | `verdict=accept` for both requests: the server accepted, and only ze refused. The relay records an Access-Accept with no EAP-Message and the signature `present`, then the same with the signature `stripped` |
| `radius-admin-pap-unsigned-legacy-freeradius` | The same stripped Access-Accept on a server row with `require-message-authenticator false`: the login completes with `source=radius`, and ze logs no BlastRADIUS discard | `verdict=accept`, and the relay records the Access-Accept it carried with the signature `stripped`, so the login cannot have ridden a signed answer |

The scenarios that prove the Filter-Id profile run `show bgp` twice: refused
for the RADIUS user, then allowed for `localop`. Ze refuses that command on a
router that runs no BGP, so their `ze.conf` carries a `bgp` block with no peer.
<!-- source: internal/le/interoplab/radius/checkers.go -- assertFilterIDProfile, deniedCommand -->

Both lab `clients.conf` files set `require_message_authenticator = yes`, so
FreeRADIUS discards any Access-Request without a valid Message-Authenticator.
Ze signs every Access-Request (draft-ietf-radext-deprecating-radius-10 Section
4.2), so every scenario in this suite and in the subscriber suite also proves
that FreeRADIUS verifies the signature ze computed. The red phase was run on
2026-10-28: with the `insertMessageAuthenticatorFirst` call in `encodeRequest`
skipped and the lab binary rebuilt, `radius-admin-pap-freeradius` failed at its
first assertion because FreeRADIUS dropped the unsigned Access-Request before
its request log recorded anything; with the call restored it passed.
<!-- source: internal/component/radius/client.go -- encodeRequest, insertMessageAuthenticatorFirst -->

The unsigned scenarios need an answer FreeRADIUS will not send. RFC 3579
Section 3.1:

> Access-Challenge, Access-Accept, or Access-Reject packets including
> EAP-Message attribute(s) without a Message-Authenticator attribute SHOULD be
> silently discarded by the NAS.

FreeRADIUS 3.2.10 writes a Message-Authenticator as the first attribute of
every Access-Accept, Access-Reject and Access-Challenge it sends over UDP:
`rad_encode` in `src/lib/radius.c` decides it from its `code2ma` table, which no
configuration item reaches, so neither an unlang `update reply` nor a proxy
server removes it. The lab therefore mounts `test/interop-radius/unsigned-relay.pl`
into the server's container, and the checker starts it there on port 1912, the
port the scenario's `ze.conf` names. The relay forwards each Access-Request
unchanged to FreeRADIUS on 1812 and each answer back to ze. In `strip` mode it
removes the Message-Authenticator and nothing else; in both modes it recomputes
the Response Authenticator (RFC 2865 Section 3). The mode is a file the checker
writes, and a missing or unknown mode forwards nothing. The image carries Perl
and its `Digest::MD5`, and no other program that speaks UDP and MD5, which is
why the relay is Perl.

The `pass` login is the control for the three ways the refusal could be read
wrongly. It proves the relay carries the conversation, that its recomputed
Response Authenticator is right (a wrong one would fail it, since `pass` mode
recomputes too), and that the counter starts at 0. The `strip` login then
differs from it by the missing attribute alone. The counter is read from ze's
Prometheus endpoint on loopback, and a series the exposition does not carry is
an error, never a zero.

The scenario passed on 2026-10-23 and discriminates: with
`verifyResponseMessageAuthenticator` answering `responseIntegrityAccepted` for
an unsigned EAP answer, as it did before the discard, and ze rebuilt, it fails
with "assertion 6: ze completed an EAP login for radiusop through answers whose
Message-Authenticator the relay removed".

`radius-admin-pap-unsigned-freeradius` passed on 2026-10-28 and discriminates:
with the presence check in `dispatchResponse` disabled (`if
w.requireMessageAuthenticator {` made `if false && ...`) and ze rebuilt, it
fails with "assertion 6: ze completed a PAP login for radiusop on an
Access-Accept whose Message-Authenticator the relay removed", and passes again
once the check is restored.

The third scenario is the one that proves `docs/guide/radius.md` is telling the
truth. RFC 2865 Section 2.2:

> For example, CHAP requires that the user's password be available in cleartext
> to the server so that it can encrypt the CHAP challenge and compare that to
> the CHAP response.  If the password is not available in cleartext to the
> RADIUS server then the server MUST send an Access-Reject to the client.

A rejection on its own would also follow from a typo in the user file, which is
the fourth vacuity trap wearing another face: the asserted result would be
produced by a different cause than the one under test. The `radclient` PAP probe
removes it, because the storage form is then the only thing left to explain the
CHAP rejection.

Two credentials share one username on purpose. `radiusop` exists in the server's
user file AND in ze's local account list with a DIFFERENT password, so the
scenario can send the local password while RADIUS rejects it: a chain that fell
through to local bcrypt would accept that login. `localop` exists only locally
and the server answers nothing for it, which is the positive control that proves
the SSH listener and the local backend are both live before any refusal is read
as evidence.
<!-- source: internal/le/interoplab/radius/radius.go -- the suite, its pinned image, its peers and its probes -->
<!-- source: internal/le/interoplab/radius/checkers.go -- every observation, on ze's side and on the server's -->
<!-- source: test/interop-radius/mods-ze-request-log -- the linelog module the server's record comes from -->
<!-- source: internal/le/interoplab/radius/check_unsigned_eap.go -- checkEAPUnsigned, startRelay, unsignedDiscardCount -->
<!-- source: internal/le/interoplab/radius/check_unsigned_accept.go -- checkPAPUnsigned, checkPAPUnsignedLegacy, labeledCounterSum -->
<!-- source: test/interop-radius/unsigned-relay.pl -- the relay that removes the server's Message-Authenticator -->

### The FreeRADIUS subscriber suite

`./le test integration interop-radius-subscriber` puts FreeRADIUS 3.2.10, the
release the admin-login suite pins, in front of ze's subscriber RADIUS surface:
the accountant and the CoA and Disconnect listener of
`internal/component/l2tp/plugins/authradius`. Both act only on a kernel L2TP
session, which no fixture can stand in for, so the lab carries its own LAC
(xl2tpd and pppd), and ze and the LAC hold `NET_ADMIN` and `/dev/ppp`. That is
why it is a suite of its own: the admin-login suite promises no capability at
all, and the L2TP lab's RADIUS peer is a mock ze wrote. FreeRADIUS writes
every accounting record it accepts to its `ze_detail` file, and its `radclient`
is the Dynamic Authorization Client.

| Scenario | What it proves |
|----------|----------------|
| `radius-coa-duplicate-freeradius` | RFC 5176 Section 2.3 duplicate detection. With ze paused, `radclient` sends one Disconnect-Request and retransmits it on its own socket: ze answers the copies from the cache, `radclient` gets a Disconnect-ACK, and ze logs one teardown. On a second session, `radclient` sends one Disconnect-Request and gets a Disconnect-ACK, then a bash process in the FreeRADIUS container sends the very octets ze received, read from the capture, out of a socket of its own, so from a new port: ze processes it afresh and answers Disconnect-NAK, where a key blind to the port would answer the cached ACK. A tcpdump capture in ze's container confirms the retransmitted copies share port, Identifier and Authenticator, and the two clients' requests are the same octets from two ports |
| `radius-acct-restart-freeradius` | RFC 2866 Section 5.5 across a real restart. The Accounting-Start before ze restarts and the one after carry ids of the form tunnel-session-tag-counter, the two boot tags differ, and each Stop carries its Start's id, all read from FreeRADIUS's detail file |
| `radius-coa-disconnect-freeradius` | Requires both kernel shaping rates to change after CoA-ACK; a mixed valid/unsupported request must NAK without changing either rate. A valid Disconnect must ACK and produce the matching Accounting-Stop |
| `l2tp-radius-framed-protocol-reject` | Changes only FreeRADIUS's Framed-Protocol for one user: PPP must establish traffic, SLIP must produce authorization refusal and CHAP failure without Accounting-Start, then PPP must work again |
| `radius-subscriber-dns` | RFC 2548 Sections 2.7.6 and 2.7.7 through the pool (spec-home-cpe-23b AC-9). The scenario's own users file has FreeRADIUS answer alice with MS-Primary-DNS-Server 198.51.100.53 and MS-Secondary-DNS-Server 198.51.100.54 (`dictionary.microsoft`, Microsoft attributes 28 and 29, moved into the reply by rlm_files' `file_common`), and its own pppd options add `usepeerdns`. The pool writes no `dns-source` and has its own `dns-primary` 203.0.113.53, so its built-in list (radius first) must offer the RADIUS pair: pppd's `create_resolv` writes exactly those two `nameserver` lines to `/etc/ppp/resolv.conf`, and the pool's address must not appear. Not yet run |
| `radius-subscriber-framed-mtu` | RFC 2865 Section 5.12 on ze's side. The scenario's own users file has FreeRADIUS answer alice with Framed-MTU 1400 (`share/dictionary.rfc2865`, attribute 12, type integer). The suite's pppd names no `mru`, so LCP agrees on the default 1500, and that is what ze's pppN would hold with the Framed-MTU ignored. The checker requires ze's one PPP interface to report kernel MTU 1400 (`ip -j link show type ppp` in ze's container), `show l2tp session` to report `"mtu": 1400` beside `"mru": 1500`, so the 1400 cannot come from LCP, and the subscriber to ping through the session. Passes against FreeRADIUS 3.2.10. Forced red: with `pppSession.interfaceMTU` changed to ignore the Framed-MTU, the image rebuilt and the scenario rerun, it fails in the checker with "ze's ppp0 has kernel MTU 1500, want the RADIUS Framed-MTU 1400" while FreeRADIUS still sent Framed-MTU 1400 and Ze logged `framed-mtu=1400` at extraction |
| `l2tp-lns-radius-framed-route-hidden-xl2tpd` | Ze as LNS behind xl2tpd, with FreeRADIUS, on one session, four ways. Hidden AVPs (RFC 2661 Section 4.3): the scenario's own `xl2tpd.conf` adds `challenge = yes` and `hidden bit = yes`, so the LAC's `-DTEST_HIDDEN` build hides the ICRQ's Assigned Session ID (`add_callid_avp`, under the secret `handle_challenge` read from `l2tp-secrets`) and Ze, whose `shared-secret` matches, reveals it: a tcpdump capture on Ze's LNS port must show every ICRQ carrying AVP 14 with the H bit, and the session must come up. Framed-Route: the scenario's own users file returns `Framed-Route = "203.0.113.128/25 203.0.113.77 1"`, and `ip route show 203.0.113.128/25` in Ze's container must hold one route through the interface Ze routes the subscriber's address through, proto 253, metric 1, with no `via`; with 203.0.113.129/32 on the LAC's loopback, Ze must ping it. Message-Authenticator: a capture of what Ze receives from port 1812 must hold an Access-Accept carrying attribute 80, which FreeRADIUS's `rad_encode` writes first into every Access-Accept, and Ze, which requires it by default, starts the session. Clear by user: `clear l2tp session user alice` through the REST surface must answer the session, then the Accounting-Stop must reach the server's detail file, pppd's `ppp0` must go, and the /25 must leave Ze's kernel. Not yet run |

The server listens as a stock deployment does, `type = auth` on 1812 and
`type = acct` on 1813 (`site-default`), and ze sends accounting to a server
entry's `accounting-port`, 1813 by default, as RFC 2866 Section 3 asks. The
pinned `radclient` has no `-i`, which is why the two-client half replays
radclient's own octets rather than running a second `radclient`. The LAC
dials once (`redial = no` in `xl2tpd.conf`): each new session comes from the
checker restarting the LAC, so the Accounting-Start a checker reads is the
session it asked for. Ze's container sets `ze.log.l2tp.auth.radius=debug`,
because the teardown count reads the plugin's Info line and the default level
is WARN.

The duplicate and restart scenarios passed on 2026-10-20, and each discriminates. With `replayKey`
writing port 0 into the key, so blind to the source port, the two-client half fails: "ze answered Code 41,
want a fresh Disconnect-NAK (42), not the first client's cached answer". With
`genSessionID` writing the old tunnel-session-counter form, the restart
scenario fails: "Acct-Session-Id "1702-33224-1" before the restart carries no
boot tag".

<!-- source: internal/le/interoplab/radiussubscriber/radiussubscriber.go -- the suite, its peers, its grants and its preflight -->
<!-- source: internal/le/interoplab/radiussubscriber/checkers.go -- checkCoADuplicate, checkAcctRestart, judgeCapture, replayScript, capturedRequest -->
<!-- source: test/interop-radius-subscriber/site-default -- the authentication and accounting listeners -->
<!-- source: test/interop-radius-subscriber/xl2tpd.conf -- redial = no -->
<!-- source: test/interop-radius-subscriber/mods-ze-detail -- the detail module the server's record comes from -->

The two additional scenarios passed on native Ze KVM guests on 2026-10-27.
Their forced-red and restored-green proofs remain owed. The framing checker
uses radclient's Access-Accept as its reload barrier and retries HUP no sooner
than six seconds after the last signal: FreeRADIUS ignores HUP within five
seconds of the preceding reload.
After copying its initial users file, the framing peer starts through the
image's entrypoint. The pinned Debian image resolves `radiusd` to `freeradius`
there; a shell executing `radiusd` directly bypasses that translation.
The LAC sends pppd's diagnostic messages to descriptor 2: xl2tpd closes stdout
before starting pppd in kernel mode, while its foreground stderr reaches Docker
logs. This keeps the checker's CHAP-refusal observation connected to the peer.
<!-- source: test/interop-radius-subscriber/ppp-options -- logfd -->
<!-- source: internal/le/interoplab/radiussubscriber/check_coa_disconnect.go -- checkCoADisconnect -->
<!-- source: internal/le/interoplab/radiussubscriber/check_framed_protocol.go -- configureFramedServerPeer, checkFramedReject, setFramedProtocol -->
<!-- source: internal/le/interoplab/radiussubscriber/check_subscriber_dns.go -- configureSubscriberDNSPeers, checkSubscriberDNS -->
<!-- source: internal/le/interoplab/radiussubscriber/check_framed_mtu.go -- configureFramedMTUServerPeer, checkFramedMTU -->

The LAC image builds xl2tpd with `-DTEST_HIDDEN`, the one way xl2tpd 1.3.20
hides an AVP, and `xl2tpd-test-hidden.patch` makes that build compile:
upstream's `add_callid_avp` still increments a `raw` pointer the
`add_header` refactor removed. Every hidden branch tests the tunnel's `hbit`,
which stays 0 unless a LAC or LNS section sets `hidden bit = yes`, so every
other scenario, and the topology suite's `xl2tpd-lns` built from the same
image, sends what an unflagged build sends. The red check for the hidden-AVP
scenario is `revealHiddenAVPs` returning the body unchanged: the hidden,
mandatory AVP 14 then refuses the ICRQ with a CDN and no Accounting-Start
arrives. The scenario does not interpose `test/interop-radius/unsigned-relay.pl`
for an unsigned negative: the relay would put its own re-encoding between
FreeRADIUS and Ze, where the capture has to show FreeRADIUS's own answer, and
the admin-login suite's `radius-admin-pap-unsigned-freeradius` already proves
the RADIUS client both surfaces share (`internal/component/radius`) discarding
an unsigned Access-Accept.
<!-- source: test/interop-radius-subscriber/Dockerfile.lac -- TEST_HIDDEN -->
<!-- source: test/interop-radius-subscriber/xl2tpd-test-hidden.patch -- add_callid_avp -->
<!-- source: internal/le/interoplab/radiussubscriber/check_framed_route_hidden.go -- configureFramedRouteHiddenPeers, checkFramedRouteHidden, icrqAssignedSessionID, carriesMessageAuthenticator, judgeFramedRoute, clearSubscriber -->

### Independent TFTP duplicate-ACK recovery

The Linux, Docker-tagged `TestTFTPCurlDuplicateACKInterop` uses digest-pinned
curl 8.23.0 through `labtest.Run` against Ze's production TFTP handlers.
A bounded UDP relay drops DATA 2 and replays curl's previous ACK 1. It requires
no immediate DATA response, timeout recovery and an exact 1,500-byte download.
Linux receive timestamps distinguish timeout recovery from an immediate
duplicate that sat unread in a socket queue; missing timestamps or an ACK replay
outside the fault window refuse the run. The relay neither constructs client
requests nor generates acknowledgments.
Results on 2026-11-14 (arm64, Ze's kernel 7.3.0-ze in the QEMU docker-lab
guest, curl 8.23.0 aarch64 pinned by digest): the real build passes, the relay
reporting "replayed native ACK 1 once; dropped first DATA 2; kernel arrival
interval 5.007927169s; forwarded final ACK 3; curl matched all 1500 bytes
(8 relay datagrams)". With `windowSender.awaitACK` returning on an ACK that is
not for the outstanding block, where it now keeps waiting (the behavior before
519d9f4f2a), FAIL: the relay reports "DATA in answer to duplicate ACK after
36.333µs, before five-second timeout", and curl exits 28 at its 35-second limit
with 512 bytes received. The real build run again right after passes (interval
5.004289378s).
<!-- source: internal/plugins/tftpserver/tftp_curl_docker_test.go -- TestTFTPCurlDuplicateACKInterop, curlTFTPRelay.transfer -->
<!-- source: internal/plugins/tftpserver/window_send.go -- windowSender.awaitACK -->

On a Mac that run used the Docker daemon of Ze's own docker-host image. The
test binary is cross-built for linux/arm64 with `go test -c` under the feature
tags plus `docker`. `./le test qemu docker-lab` with `lab` words boots the
image under HVF, forwards the guest's Docker socket to the host, and runs the
host `le` with those words and `DOCKER_HOST` naming the forwarded socket. The
words run the binary in a `docker:cli` container on the guest's host network
with the guest's Docker socket mounted, because the relay, Ze's server and the
curl container must share the guest's loopback, and the test needs Linux
receive timestamps. The guest mounts the checkout at its host path, so the
container bind-mounts the binary from the path it was built at. The docker-lab
`command` mode cannot run the test, because that mode starts no Docker daemon.
No `./le` action selects one docker-tagged package test for this route yet:
`./le test integration docker-peers` runs every docker-tagged package, against
the Docker daemon the host reaches.
<!-- source: internal/le/test/qemu/dockerlab.go -- runDockerLab, dockerLabEnviron, Run.dockerLabShares -->

### Ze's TFTP server against tftp-hpa and curl options

Two Linux, Docker-tagged tests in `tftp_hpa_docker_test.go` drive Ze's
production TFTP handlers (`ServeConn`) with independent clients, through a
relay that copies every datagram both ways and records the client's RRQ
options, the server's OACK and the longest run of DATA blocks between two
ACKs. The relay constructs nothing.

- `TestTFTPHPAWindowsizeInterop` builds the tftp-hpa 7.2 client from its
  release tag (`test/interop-tftp/Dockerfile.tftp-hpa`, which refuses any
  other commit) and downloads a 300-block file twice: with the client's
  default request (windowsize 64) and with `-W 1000`. Each must be granted
  windowsize 64, be sent in windows (64 DATA blocks between ACKs), and match
  the file's SHA-256. With `grantWindowsize` forced to one block the OACK
  carries no windowsize and the test goes red.
- `TestTFTPCurlTimeoutInterop` runs curl 8.23.0 with its default options,
  whose RRQ carries `timeout 5` for `--max-time 25`. The OACK must echo that
  timeout and curl must deliver the exact file. With the timeout left out of
  the OACK the test goes red.

Both run on a Mac the way the dnsmasq test below does: the test binary is
cross-built with `-tags docker` and run in a `docker:cli` container on the
`ze` Colima VM's host network.
<!-- source: internal/plugins/tftpserver/tftp_hpa_docker_test.go -- TestTFTPHPAWindowsizeInterop, TestTFTPCurlTimeoutInterop, optionRelay -->

### Ze's TFTP client against dnsmasq

The Linux, Docker-tagged `TestTFTPClientDnsmasqInterop` builds dnsmasq 2.91
from `test/interop-tftp/Dockerfile.dnsmasq` through `labtest.Start` and runs it
on the host network, because dnsmasq answers each transfer from a fresh port
(its TID) that a published port does not carry. Ze's client fetches a
116-block file, a file of exactly three 1468-octet blocks and an empty file,
and must negotiate blksize 1468 and tsize equal to the file size, fall back to
a window of one block (dnsmasq acknowledges no windowsize), and deliver the
exact bytes; the last fetch runs through the scheme table with a SHA-256. With
`tftp.ParseOACK` broken to grant nothing, the client refuses dnsmasq's
1468-octet block 1 with ERROR 4 and the test goes red. On a Mac, where Colima's
port forwarder does not reach the container's transfer port, the test binary is
cross-built for linux/arm64 with `go test -c -tags docker` and run in a
`docker:cli` container on the VM's host network with the Docker socket mounted.
<!-- source: internal/core/fetch/tftp_dnsmasq_docker_test.go -- TestTFTPClientDnsmasqInterop -->


### The freeRouter RSVP-TE suite

`internal/le/interoplab/rsvpte/` puts up to four nodes on one Docker segment,
`172.29.81.0/24`, in four roles: `ingress` (host 2), `transit` (3), `egress`
(4) and `relay` (5). A scenario directory decides which implementation fills
each role by the files it carries: `<role>.conf` makes the role a Ze node
answering on the container address `.<host>`, and
`<role>-hw.txt` with `<role>-sw.txt` makes it a freeRouter node answering on
its own address `.<10+host>`. A role with neither file is absent. Nodes start
downstream first, so the first PATH meets nodes that already listen. The
addresses are fixed because the configurations in each scenario directory name
them. Two shapes are used: freeRouter, Ze, freeRouter, where freeRouter
originates and Ze relays; and Ze, freeRouter, Ze (and Ze, freeRouter, Ze, Ze),
where Ze originates PATH, ResvErr, ResvTear, PathErr and strict hops and
freeRouter is the independent implementation that parses, relays and
re-encodes them. A Ze head-end tunnel in this suite requests `fast-reroute`,
because freeRouter's `packRsvp.parseDatPatReq` refuses a PATH without
SESSION_ATTRIBUTE and Ze emits that object only for a protected tunnel and a
bypass. A third shape puts Ze at the point of local repair: Ze ingress, Ze
PLR, freeRouter relay on the bypass, freeRouter egress as the merge point. Each freeRouter owns its own IPv4 stack
and MAC: its container command (`FreeRtrScript`) makes the container's `eth0`
promiscuous and joins it to the jar through the upstream `rawInt.bin`, so the
suite needs Docker alone, never host root, a TAP device or a network namespace,
and no container runs privileged: a freeRouter holds `NET_ADMIN` and `NET_RAW`.
A Ze node holds `NET_ADMIN` to program MPLS labels and VLANs. A VLAN is a link
of the shared core ("Separate links between daemons"): `labLinks` holds each
scenario's `interoplab.Link` declarations, and the core's start wrapper builds
a member's devices before its container command runs. The one user is
`plr-backup-path-to-egress-merge-point`, whose protected link is VLAN 100 on
`10.0.14.0/24` with the Ze PLR (`transit`, host 3, so `10.0.14.3`) as its one
member under the device name `prot0` (`Devices`), because `transit.conf` and
the checker name it, and the freeRouter egress as its `External` end: the
egress's `rtr-sw.txt` holds `interface ethernet1.100` at `10.0.14.14`, reached
over `rawInt.bin`, so its container gets no device. The node's container
command (`zeNodeScript`) adds the routes the role's optional
`<role>-net.txt` declares, one `route <prefix> via <gateway>` per line, and a
line of any other shape, a `vlan` line included, refuses the run. The command
writes its MPLS sysctls at run time, input on `eth0` and on each link device
the wrapper built (`linkDevices`, from `interoplab.LinkMemberships`), so it
runs under `ze-lab-net-sysctl` with `/proc/sys` writable. No scenario carries
a shell script: the commands are built in Go from typed declarations. The preflight
reads `/proc/sys/net/mpls/platform_labels` with no grant, loads no module, and
refuses a host kernel without MPLS routing with the host command that loads it.

Every assertion reads what a peer received. Every container, Ze or freeRouter,
runs `tcpdump -vvv` on its `eth0` into `/run/fr/rsvp.txt`, RSVP and every
MPLS-labelled frame, because a PATH carried through a bypass LSP is labelled.
The checker parses that text: a message Ze
logs as sent counts for nothing until the peer's capture holds it.

| Scenario | What the peers observe |
|----------|------------------------|
| `transit-loose-ero-expansion` | freeRouter ingress, Ze transit, freeRouter egress. The ingress names Ze and the egress loopback as loose hops and prepends its own next hop, Ze, as a strict subobject (`ipFwdTab.fillRsvpFrst`), so it signals `[Ze strict, Ze loose, egress loopback loose]`. Ze's native route to the loopback runs through `.14`, which no subobject names, so the PATH the egress captures carries `.14` ahead of the still-loose loopback (RFC 3209 Section 4.3.4.1 steps 5 and 6). The ingress captures Ze's RESV with a label and an LSP_TUNNEL_IPv4 FILTER_SPEC naming the sender (RFC 3209 Section 4.6.3.1, class 10 C-Type 7, not a class 11 SENDER_TEMPLATE), and Ze's MPLS table holds a swap via `.14` |
| `plr-backup-path-to-egress-merge-point` | Ze ingress, Ze PLR, freeRouter relay `.15`, freeRouter egress `.14`. The ingress asks facility protection for a tunnel whose protected hop is the PLR's `prot0`, VLAN 100 to the egress at `10.0.14.14`; the PLR's configured bypass runs untagged through the relay and merges at that egress. Before the fault the egress holds no backup PATH. The checker takes `prot0` down, and the egress captures, through the bypass, a PATH whose sender and RSVP_HOP are the PLR and whose ERO is `10.0.14.14` alone; the PLR captures at least two labelled RESVs from the egress naming its own sender and answers none with a ResvErr (RFC 4090 Sections 6.1 and 6.4). The egress answers from its `eth0` address `.14`, not from `10.0.14.14`, and Ze accepts an alternate merge-point source only when a live native IGP database attributes it to the same node, so the PLR and the egress run OSPF on `eth0` (freeRouter router-id `10.0.14.14`) and the checker waits for a Full adjacency, read through `show ospf neighbor` on the PLR, and then for the egress's router-LSA to carry its point-to-point link (48 octets or more in `show ospf database \| limit type router`), before it takes `prot0` down: the egress re-originates that LSA after the adjacency forms, and until it arrives nothing ties `.14` to `10.0.14.14`. After the cut the ingress keeps refreshing its PATH, whose ERO still names `10.0.14.14` strict across the failed link; the PLR relays it through the bypass, and the checker fails on a Routing Problem PathErr for the protected LSP-ID 1 within three refreshes (RFC 4090 Section 6.4.3). The Notify `Tunnel locally repaired` for LSP-ID 1 and a Routing Problem for a new LSP-ID the ingress signals over the same ERO are correct and do not count. Because a PLR that dropped the refresh in silence would send no PathErr either, the checker then waits until the protected PSB's lifetime has passed since the cut (10.5 seconds, RFC 2205 Section 3.7 with K = 3 and the ingress's 2-second refresh) and requires a further backup PATH at the egress and a further labelled RESV from the merge point at the PLR. freeRouter is the merge point only as an egress: it keys the backup PATH by sender and LSP-ID as a new LSP, and has no transit merge |
| `transit-strict-hop-forwarded` | Ze ingress, freeRouter relay `.15`, Ze transit, freeRouter egress `.14`. The Ze ingress names every hop strict. The PATH the egress captures from Ze carries the ERO shortened to strict `.14` alone, the Ze ingress captures a labelled RESV relayed by freeRouter, and the Ze transit holds a swap via `.14` |
| `transit-strict-hop-outside-refused` | Ze ingress, freeRouter relay, Ze transit. The last strict hop's native route at the transit runs through a node outside both abstract nodes, so the transit sends PathErr Routing Problem / Bad strict node (24/2) and never forwards the PATH (RFC 3209 Section 4.3.3.1). The Ze ingress captures that PathErr as freeRouter relays it, naming the transit as the error node |
| `ingress-resv-error-relayed` | Ze ingress, freeRouter relay, Ze egress. The ingress interface reserves less than the tunnel asks, so the ingress refuses the RESV freeRouter relays and sends a ResvErr naming itself, Error Code 1 Admission Control failure, value 2. The Ze egress captures that ResvErr from freeRouter with the error node, code and value intact (RFC 2205 Sections 2.5 and 3.1.8) |
| `transit-resv-tear-relayed` | Ze ingress, freeRouter relay, Ze transit, Ze egress. Once the LSP is up the egress is frozen with `SIGSTOP`, so the transit's reservation times out while its path state is refreshed; the transit sends a ResvTear upstream, and the Ze ingress captures it as freeRouter relays it (RFC 2205 Section 3.1.6) |
| `transit-resv-increase-refused-in-place` | freeRouter ingress, Ze transit, patched freeRouter egress. The ingress tunnel signals 10 Mbit/s (`bandwidth 10000`) and the transit's `eth0` reserves 100 Mbit/s. The egress's second RESV, answering the ingress's first PATH refresh (freeRouter refreshes every 120 s), raises its reservation in place to 1 Gbit/s, same session, sender and LSP-ID. The transit captures that RESV, and the egress captures Ze's ResvErr naming the transit, Error Code 1 value 2, ERROR_SPEC flags `0x01` (InPlace). The transit's swap stays installed and the ingress never receives the raised rate (RFC 2205 Section 3.1.8) |
| `transit-ff-resv-unknown-sender` | freeRouter ingress, Ze transit, patched freeRouter egress. Every RESV the egress sends is fixed-filter, with a second flow descriptor naming LSP-ID+1 of the same sender, which never signalled a PATH. The egress captures one ResvErr from the transit naming only that LSP-ID, Error Code 4 No sender information, and no ResvErr naming the real sender. The ingress receives a labelled RESV naming only the real sender, and the transit holds its swap (RFC 2205 Section 3.1.8) |
| `egress-implicit-null-penultimate-pop` | freeRouter ingress, Ze transit, patched freeRouter egress. Every RESV the egress sends distributes Implicit NULL, label 3, so Ze is the penultimate hop. The transit captures that RESV, the ingress receives Ze's RESV carrying a label Ze allocated, not 3, and Ze's MPLS table pops that label toward `.14` with no outgoing label: no `as to` (RFC 3032 Section 2.1) |
| `transit-resv-state-expires` | freeRouter ingress, Ze transit, freeRouter egress. Once the LSP is up and Ze holds its swap via `.14`, the checker freezes the egress's Java process with `SIGSTOP`, so no RESV refreshes Ze's reservation while the ingress keeps refreshing the path. The ingress captures a ResvTear from Ze, none of which existed before the freeze, and Ze's MPLS table drops the swap via `.14` (RFC 2205 Sections 2.3 and 3.1.6). The freeRouter egress advertises its fixed 120-second refresh period in the RESV's TIME_VALUES, so Ze, with refresh-multiplier 3, times the reservation out about six minutes after the freeze, and the checker waits that long |

The checker compares the ERROR_SPEC code and value as the numbers tcpdump
prints in parentheses, because tcpdump names no code for every value: it prints
Admission Control failure as `unknown (1)`.

The pinned freeRouter originates only PATH, PathTear and RESV. It relays
PathErr, ResvErr and ResvTear but never originates them. It encodes its
configured ERO hops as loose (`clntMplsTeP2p.workDoer`,
`ipFwdTab.fillRsvpPack`) and prepends one strict subobject for its own next
hop unless the first hop is already strict (`ipFwdTab.fillRsvpFrst`), and it
routes each hop without reading the strict bit (`rtrRsvpIface.getHop`), so it
does not enforce strict hops. It signals one fixed bandwidth for the life of
an LSP, and sends only shared-explicit RESVs naming its own sender. In every scenario
where Ze originates a message, freeRouter is the independent implementation
that parses it, keeps the state it needs to relay it, and re-encodes it toward
the next Ze node: the evidence is that freeRouter accepts and relays what Ze
originates, not that freeRouter enforces strict hops or originates ResvErr,
ResvTear or PathErr itself.

The image is built with two patches. The second, `ze-ospfv3-sr-sid-types.patch`,
touches OSPFv3 Segment Routing alone and no scenario of this suite runs that
code ("OSPFv3 Segment Routing against freeRouter" below). The first is
`test/interop-rsvpte/freertr/ze-interop-resv.patch`,
because the pinned jar can neither raise a reservation in place, name a
sender it has no path for, nor distribute Implicit NULL as an egress
(`rtrRsvpIface` always sends the label it allocated). The patch adds three knobs to the RESV a freeRouter
egress originates, each off unless its environment variable is set, so every
scenario that sets neither runs the upstream behavior. A scenario sets them in
`<role>-env.txt`, one `NAME=value` per line, which the lab passes to that
freeRouter container and refuses when a line is not `NAME=value`.
`FREERTR_ZE_RESV_RATE_AT=n:rate` sends only the n-th RESV with its FLOWSPEC
rate (bytes per second) raised; `FREERTR_ZE_RESV_FF_EXTRA_SENDER=1` makes every
RESV fixed-filter and appends a second flow descriptor (FLOWSPEC, FILTER_SPEC
with LSP-ID+1, LABEL); `FREERTR_ZE_RESV_IMPLICIT_NULL=1` puts label 3 in the
LABEL object of every RESV in place of the allocated label.

Two scenarios depend on objects RFC 2205 makes optional and freeRouter's parser
requires. `packRsvp.parseDatPatErr` refuses a PathErr without an ADSPEC, which
`transit-strict-hop-outside-refused` relies on, and `packRsvp.parseDatResTer`
refuses a ResvTear without a FLOWSPEC, which `transit-resv-tear-relayed` relies
on. The PathErr sender descriptor is "<SENDER_TEMPLATE> <SENDER_TSPEC>
[ <ADSPEC> ]" (Section 3.1.3), and "FLOWSPEC objects in the flow descriptor list
of a ResvTear message will be ignored and may be omitted" (Section 3.1.6). Ze
sends both objects (`buildPathErr`, `buildReservationControl`), so both
scenarios pass against the unpatched image. Before Ze carried them, freeRouter's
capture held Ze's message and freeRouter never relayed it.

<!-- source: internal/le/interoplab/rsvpte/rsvpte.go -- the suite, its topology, labLinks, linkDevices and its MPLS preflight -->
<!-- source: internal/le/interoplab/rsvpte/checkers.go -- every observation, read from a peer's capture -->
<!-- source: internal/le/interoplab/rsvpte/zenode.go -- FreeRtrScript, zeNodeScript, readZeNodeNet -->
<!-- source: test/interop-rsvpte/freertr/ze-interop-resv.patch -- the three test-only RESV knobs -->
<!-- source: internal/le/interoplab/rsvpte/rsvpte.go -- freeRtrEnvironment reads <role>-env.txt -->

### OSPFv3 Segment Routing against freeRouter

`ospfv3-sr-labels-freertr`, in the shared suite, has Ze and freeRouter exchange
RFC 8666 Prefix-SIDs over one point-to-point OSPFv3 adjacency. FRR cannot be the
peer, because its `ospf6d` has no Segment Routing. freeRouter runs the RFC 8362
sparse mode Ze runs: the legacy LSAs carry the topology and the Extended LSAs
carry the SIDs.

The two label blocks have different bases, so each label names the router that
asked for it. Every label is read where the receiver programs it:

| Reading | Where | Proves |
|---------|-------|--------|
| `16100 as to 30100`, out of `eth0` | Ze's kernel label table | Ze read freeRouter's Prefix-SID (index 100) and its SRGB (base 30000) |
| `30200`, remote label `16200` | freeRouter's `show mpls forwarding` | freeRouter read Ze's Prefix-SID (index 200) and its SRGB (base 16000) |
| `15000` popped toward `fe80::14`, out of `eth0` | Ze's kernel label table | Ze's own Adjacency-SID reaches the kernel with its interface |
| `16200 dev lo` | Ze's kernel label table | Ze pops the label it asked freeRouter to keep (`no-php`) |
| An echo request with label 16200, and Ze's reply | Ze's capture on `eth0` | freeRouter sends that label and Ze delivers the packet |

A router installs only its own Adjacency-SID, so that row needs the Full
adjacency and nothing from the peer's Segment Routing. The scenario does not
prove that freeRouter reads an Adjacency-SID, because it has no reader for one.

The last row is caused by a freeRouter `ping` from its loopback. The reply is read as
it leaves Ze, so the scenario does not judge whether freeRouter pops its own label.
The capture keeps unlabelled ICMPv6 too, and an echo request without the label fails
the check. Before Ze starts, its container gets the prefix on `lo`, the capture, and
`net.mpls.conf.eth0.input=1`, without which the kernel drops every labelled packet.
That device does not exist when Docker applies `--sysctl`, so Ze's container writes the
value itself, under the `ze-lab-net-sysctl` AppArmor profile.

freeRouter writes and reads the OSPFv3 Prefix-SID, and writes the OSPFv3
Adj-SID, as sub-TLV type 2, the OSPFv2 number. RFC 8666 Sections 6 and 7.1
assign 4 and 5, so Ze ignores the first and freeRouter ignores Ze's.
`test/interop-rsvpte/freertr/ze-ospfv3-sr-sid-types.patch` corrects the numbers
and leaves OSPFv2 alone. It stays in the lab: no line of it is in Ze, and it has
not been submitted upstream.

The scenario starts freeRouter because it carries `freertr-sw.txt` and
`freertr-hw.txt`. The image is the RSVP-TE suite's, so one Dockerfile and one
upstream pin serve both suites, and it is built only for a run that selects such
a scenario. The checker queries the jar through `tcp2vrf`, which opens
127.0.0.1:2323 inside the container toward freeRouter's own telnet server.
Each query is one session: `nc -e` hands the connection to a shell that sends the
command and `exit`, then reads until freeRouter closes. A freeRouter `ping` drops the
input that waits, that `exit` included, so the shell sends `exit` again each second
until the session closes. BusyBox `nc` fed from its
stdin cannot do that: it ends the session early once stdin ends, and runs on after
freeRouter closes while stdin stays open. A session that does not close within 15 s
exits 143 and its error prints what did arrive. When a reading fails, the report
adds freeRouter's output file and the whole console session of `show logging`,
`show ipv6 ospf 1 interface` and `show ipv6 ospf 1 neighbor`.

freeRouter's configuration suppresses the prefix of its Ethernet interface,
which holds a link-local address alone: it would otherwise advertise `fe80::/64`.

<!-- source: internal/le/interoplab/bgp/prepare_freertr.go -- freeRtrPeers, freeRtrImages, freeRtrShow, freeRtrShowScript -->
<!-- source: internal/le/interoplab/bgp/check_ospfv3_sr_freertr.go -- ospfv3SRReadings, checkOSPFv3SRLabels, freeRtrEvidence -->
<!-- source: internal/le/interoplab/bgp/prepare_sr_own_sid.go -- prepareZeOwnSID, srOwnSIDEchoVerdict -->
<!-- source: test/interop-rsvpte/freertr/ze-ospfv3-sr-sid-types.patch -- rtrOspfSr putPref, getPref, putAdj -->

### The topology suite

The topology suite (`internal/le/interoplab/topology`) runs the scenarios no
single protocol suite owns: several Ze nodes, each with its own name and its
own configuration file, beside peers whose images other suites declare, on
named links (see "Separate links between daemons"). A scenario directory
under `test/interop-topology/scenarios/` carries only the nodes'
configuration files. Its Go register file declares the nodes in start order
(name, registered image, host number, configuration file), the links and the
checker, and `Discover` joins the directory with that declaration as it does
for every suite, so a directory with no declaration is an error.

| Scenario | Nodes and links | What the checker proves |
|----------|-----------------|-------------------------|
| `ze-static-link-chain` | Ze nodes `ze-a`, `ze-b`, `ze-c` on links `a-b` (VLAN 181, `10.181.1.0/24`) and `b-c` (VLAN 182, `10.181.2.0/24`), B forwarding; `outside` on `eth0` alone, running only tcpdump on `ip net 10.181.1.0/24 or arp net 10.181.1.0/24`. A ping from `outside` to a link address proves nothing: Linux answers ARP for any local address on any interface (`arp_ignore` 0), so `ze-b` answers `10.181.1.3` from its own `eth0`. The checker flushes `ze-a`'s neighbours on the link so its ARP for `ze-b`, a tagged broadcast, reaches `outside`'s port. Each node's file carries `interface { backend kernel; }`: with no `interface` block the interface component loads no backend, and `show interface \| summary` answers `iface: no backend loaded` | each node answers `show interface \| summary` by name; A pings C through B; `outside`'s capture (`tcpdump -e`) holds a frame of link `a-b` with its 802.1Q tag, and none without it |
| `two-ze-pppoe-link` | a Ze PPPoE client and a Ze PPPoE server on a link with no prefix; an observer on `eth0` alone | the client holds an address from the server's pool on a ppp device (assigned only once IPCP is Opened), the server's kernel PPPoE table holds the session on the link device, and the observer received no untagged PPPoE discovery frame. Its capture filter also matches the link's own tagged frames, because veth hands the tag to the packet socket out of band, so the checker reads the capture with `tcpdump -e` and counts only lines without an 802.1Q header |
| `pppoe-mss-pmtu` | Ze CPE `ze-cpe` dialing accel-ppp `accel` on link `access` (VLAN 184, no prefix) with MTU 1492; `lan-host` behind Ze on link `lan` (VLAN 185, `10.185.1.0/24`); `server` beyond accel-ppp on link `core` (VLAN 186, `10.186.1.0/24`), capturing SYNs | Ze's `pppoe0` holds an IPCP address and reports MTU 1492, its table lists `tcp option maxseg size set rt mtu`, and the server captures the SYN lan-host offered with MSS 1460 as 1452 and the one offered with 1200 as 1200 |
| `access-up` | the access chain (below): Ze CPE `ze-cpe`, running the home-CPE lab's converted configuration with one lab addition (subnet `10.77.0.0/24` on `br0`, with no `dns-server` and no `dns-source`, reserving `10.77.0.50` for `lan-res-c`), on link `access` (VLAN 191, no prefix) and on link `lan` (VLAN 197, no prefix) with `lan-client` and `lan-res-c` (dhcpcd), to Ze LAC `ze-lac`, which relays the empty Service-Name over link `core` (VLAN 192, `192.0.2.0/24`) to Ze LNS `ze-lns`, which checks CHAP with `freeradius` on the same link | the LAC's access capture holds a PADO with a zero-length Service-Name and a PADS with a non-zero session; the LAC holds one tunnel to the LNS with one session, the kernel PPPoE session on its access device, and no addressed PPP device; FreeRADIUS logged an Accept for `cpe@lab.example.net` with a CHAP-Password, no User-Password, NAS-Identifier `ze-lns` and NAS-IP-Address and source `192.0.2.3`; the LNS session names the user and holds `203.0.113.1`, its detail reports `mru` 1492 and `auth-method` `chap-md5`, its core capture holds its LCP Configure-Request with MRU 1492; the CPE's `pppoe0` holds `203.0.113.1` with MTU 1492, its `show interface pppoe-client` reports `pppoe0` up with `dns-servers` `192.0.2.53` then `192.0.2.54`, the two servers the LNS offered in IPCP, while its resolv.conf holds only the converted configuration's static `system name-server 192.0.2.53`, because a static server wins over every learned one; `lan-res-c` then binds `10.77.0.50` and its `dhcpcd --dumplease` holds `domain_name_servers` exactly `192.0.2.53 192.0.2.54`, the IPCP pair in order, which only the subnet default reaching its `received` class hands out (without the IPCP lease `received` is empty and option 6 is omitted); the CPE's eth0 holds no address, its route to `100.64.0.1` leaves on `pppoe0`, it pings that address with no loss, and the LNS's PPP device toward the subscriber received at least the pings sent |
| `access-pool` | the access chain, with FreeRADIUS answering `cpe@lab.example.net` with no Framed-IP-Address | the CPE's `pppoe0` holds an address in `100.64.0.0/24`, the LNS session holds the same one, and `show l2tp pool` reports one address allocated, to that session |
| `access-accounting` | the access chain, with the LNS's `acct-interval 60` | FreeRADIUS's `ze_detail` holds the session's Start, an Interim-Update and, once the CPE is stopped (its PPPoE client sends PADT), the Stop, all under one Acct-Session-Id and carrying `203.0.113.1`, the Stop counting at least the 20 560 octets a 20-packet ping of 1000-octet payloads carried each way |
| `access-wholesale` | the access chain with the scenario's own LAC, which relays the realm `lab.example.net` (`relay-realm`) and so hands the LNS the proxy LCP AVPs of RFC 2661 Section 4.4.5, and an LNS set `proxy-lcp renegotiate` | the CPE's `pppoe0` holds `203.0.113.1`; FreeRADIUS logged the LNS's CHAP Accept for `cpe@lab.example.net`; the LNS session detail reports `mru` 1492, `auth-method` `chap-md5` and `proxy-lcp` `renegotiated`; the LNS's core capture holds its own LCP Configure-Request with MRU 1492, which an LNS that accepted the proxy never sends; the subscriber pings across |
| `l2tp-lns-lcp-renegotiate-pppd` | `access-wholesale` with pppd 2.5.5 (rp-pppoe plugin, the PPPoE suite's `ze-pppoe-client` image) as subscriber `pppd@lab.example.net` | pppd's `ppp0` holds `203.0.113.1`; the LNS session reports `proxy-lcp` `renegotiated` and `chap-md5`; the LNS's core capture holds its LCP Configure-Request; pppd's debug log holds two received LCP Configure-Requests and two sent Configure-Acks (the LAC's negotiation and the LNS's renegotiation, RFC 1661 Section 4.3), a CHAP success and the IPCP address; pppd pings `192.0.2.3` over the default route `defaultroute` puts on `ppp0` (its `eth0` is flushed, so nothing else reaches the core) |
| `conversion` | the home-CPE lab (below) with `lan-client` on the CPE's bridge | `conversion-record.md` names every line of `vyos.conf` with its own text and a Ze form or a dropped reason; every scenario whose `ze-cpe` node runs mounts the rendered conversion (only `pppoe-mss-pmtu` is exempt); `ze config validate` passes on the file the CPE mounted; the CPE's `pppoe0` holds `203.0.113.1` and the kernel holds `br0`, `wg0` and `vti0` |
| `lan-services` | the home-CPE lab with `lan-client`, `lan-res-a` and `lan-res-b` (dhcpcd), `lan-host` (static `192.168.50.10`) and `web` | `lan-client` binds inside `192.168.50.100`-`199`; `lan-res-a` binds `192.168.50.30` and `lan-res-b` `10.99.0.40` (the later subnet); `web` captures `lan-host`'s fetch from `203.0.113.1`; SYNs offered with MSS 1460 and 1300 arrive as 1400 and 1300; `web` gets no answer from `203.0.113.1:22` while the CPE's default-drop counter advances, and `lan-host` completes TCP to `192.168.50.1:22`; an active-mode FTP download completes |
| `road-warrior` | the home-CPE lab with `lan-res-a`, `web` and `wg-client` | the CPE's `wg show wg0 dump` lists port 51820 and the laptop's key with a preshared key and `10.88.0.2/32`; `wg-client` holds a handshake, pings `lan-res-a` and fetches from `web`, which captures the SYN from `203.0.113.1` |
| `mgmt-tunnel` | the home-CPE lab with `lan-client`, `strongswan` (`vpn.example.net`) and a `dns` gated shut | no IKE SA while DNS is down; once it answers, strongSwan's SA sits on `203.0.113.1[4500]` with the CHILD_SA narrowed to `::/0` both sides; an IPv6 ping across `vti0` loses nothing and each simplex SA's bytes advance on both peers. The CPE holds a P-256 key: the P-256 variant of `spec-home-cpe-11` AC-9 |
| `mgmt-tunnel-ed25519` | `mgmt-tunnel` with the lab issuing the CPE an Ed25519 key (PKCS #8) under the same P-256 CA | every `mgmt-tunnel` clause, and strongSwan's log holds `authentication of 'cpe.lab.example.net' with ED25519 successful`, the line `pubkey_authenticator.c` `process()` writes only after the signature verified, so Ze signed its IKE AUTH with Ed25519 under RFC 8420 |
| `access-wholesale-accel-lns` | the access chain with `access-wholesale`'s realm-relaying LAC, accel-ppp 1.14.0 as the LNS on link `core` at `192.0.2.3` in place of `ze-lns`, checking CHAP from its own `chap-secrets`, and no FreeRADIUS | the CPE's `pppoe0` holds `203.0.113.1`, the address accel-ppp's `chap-secrets` names; accel-ppp's verbose log holds an LCP Configure-Request and a Configure-Ack it received (the CPE, Opened with the LAC, renegotiated when accel-ppp, which skips the proxy LCP AVPs in `l2tp_recv_ICCN`, sent its own request), a CHAP Response naming `cpe@lab.example.net` and its CHAP Success; the CPE pings `100.64.0.1` across and accel-ppp's PPP device received at least the pings sent |
| `l2tp-lac-realm-relay-accel-ppp` | `spec-home-cpe-14`'s realm path: pppd 2.5.5 subscribers `pppd` (`pppd@lab.example.net`) and `pppd-stray` (`pppd@other.example.net`) on link `access` (VLAN 191, no prefix) to Ze LAC `ze-lac`, which relays the realm `lab.example.net` (`relay-realm`) over link `core` (VLAN 192, `192.0.2.0/24`) to accel-ppp 1.14.0 at `192.0.2.3`, whose `chap-secrets` holds `pppd` only; no FreeRADIUS | `pppd`'s `ppp0` holds `203.0.113.1`, the address accel-ppp's `chap-secrets` names; the LAC holds one L2TP session, reporting `relay-realm` `lab.example.net`, `relay-remote` `lns`, `proxy-lcp-sent` and `proxy-auth-sent` true; accel-ppp's verbose log holds an LCP Configure-Request and a Configure-Ack it received, a CHAP Response naming `pppd@lab.example.net` and its CHAP Success (it skips the proxy AVPs in `l2tp_recv_ICCN` and renegotiates); `pppd` pings `100.64.0.1` across; `pppd-stray`'s log holds the LAC's own CHAP Failure `no users configured` (the local auth handler, with no user configured) and no CHAP success, and accel-ppp's log never names it |
| `l2tp-lac-realm-relay-xl2tpd` | `l2tp-lac-realm-relay-accel-ppp` with xl2tpd 1.3.20 and pppd 2.5.5 as the LNS (`xl2tpd-lns`, the RADIUS subscriber suite's `ze-radius-subscriber-lac` image), answering the LAC's tunnel challenge from `l2tp-secrets` and checking CHAP from its pppd's `chap-secrets`, which holds `pppd` only | `pppd`'s `ppp0` holds `203.0.113.1`, handed by xl2tpd's `ip range`; the LAC session reports the same four keys; xl2tpd logs `Call established with 192.0.2.2` (`control_finish`, on the ICCN, whose proxy AVPs it ignores); the LNS pppd's debug log holds a received LCP Configure-Request and Configure-Ack, a CHAP Response naming `pppd@lab.example.net`, the CHAP Success it sent and `remote IP address 203.0.113.1`; `pppd` pings `100.64.0.1`; `pppd-stray` is refused by the LAC as above and the LNS pppd's log never names it |
| `pppoe-dhcpv6-pd-ze-client` | a Ze CPE with its own file (`pppoe0`, `ipv6` with `accept-ra 2`, `autoconf`, `forwarding` and `dhcpv6 pd length 56`; `ethernet lan0 unit 0` with `forwarding`, `delegated-prefix pppoe0 subnet-id 1` and `router-advertisement` at intervals 3 to 4 seconds and `router-lifetime 1800`) dialing accel-ppp 1.14.0 on link `access` (VLAN 198, no prefix), accel-ppp running IPv6CP, `ipv6_nd` and `ipv6_dhcp` with a /60 delegate pool and `2001:db8:ffff::1` on its loopback; `slaac-host` (the Knot image's dhcpcd 10.5.2, kernel Router Discovery and SLAAC off) on link `delegated-lan` (VLAN 199, no prefix), which the CPE reaches as `lan0`; the CPE records every RA it sends on `lan0` from its prestart | `spec-home-cpe-8`. Phases 1 to 3: `pppoe0` holds one `fe80::/64` from a non-zero identifier and no `pppN` holds one; `pppoe0`'s `accept_ra` is 2, `forwarding` and `autoconf` 1; `::/0` goes via `fe80::1` (accel-ppp's `ipv6-intf-id`) on `pppoe0`; `pppoe0` holds a SLAAC /64 from `2001:db8:198::/48`; accel-ppp's log holds a Solicit carrying IA-PD with the hint `::/56`, then either a Request for a /60 from `2001:db8:2000::/40` and the Reply delegating it, or, when the Solicit carried Rapid Commit, accel-ppp's Rapid Commit Reply delegating a /60 from that pool and a later Renew or Rebind from the CPE naming that exact prefix (RFC 7084 WPD-3). The two-message exchange sends no Request, so the CPE's Renew is its word that it kept the prefix: RFC 9915 Section 18.2.4 forbids a client to include a prefix it did not obtain, and Ze's client renews with the `::/56` hint when it holds none. accel-ppp's `pref-lifetime 60` puts T1 at 30 seconds, inside the checker's wait. Phases 4 and 5 (`checkDelegatedLAN`): `lan0` holds the delegated /60's subnet 1 with `::1`, its lifetimes finite and no longer than accel-ppp's 120 and 60 seconds; the CPE's own `forwarding` units hold `net.ipv6.conf.all.forwarding` at 1 (Linux forwards no IPv6 packet without it, and the checker writes no sysctl, so a Ze that leaves it off fails the ping), and the checker starts dhcpcd, which holds a SLAAC address in that /64, `::/0` via `lan0`'s link-local and a route to the /60 from the RIO, and pings `2001:db8:ffff::1` across the CPE. Every captured RA carrying the /64 is judged against the accel-ppp Reply before it: the PIO's valid and preferred lifetimes and the RIO's lifetime are no longer than what remained of the lease, a second and a half of clock rounding allowed, the RA carries the RIO and Router Lifetime 1800, and at least one such RA left ten seconds or more after its Reply, so lifetimes that never count down fail (red walk: the RFC 9915 Section 6.3 bound removed). The checker then sets accel-ppp's PADO-delay to -1, so the CPE cannot dial again, and runs `accel-cmd terminate username alice`: the first RA with Router Lifetime 0 leaves within five seconds of the termination, no later RA carries more (red walk: the W input forced true), and dhcpcd drops `::/0` via `lan0` and logs `no longer a default router (lifetime = 0)` (RFC 7084 G-5). The client writes the three sysctls on each new session device at run time, through the sysctl component, so the CPE runs as a run-time net sysctl writer (`netSysctlWriter`: `/proc/sys` writable under the net-only AppArmor profile) and the checker polls each value |
| `access-reconnect` | the home-CPE lab with `lan-host`, `web`, `strongswan` and `dns`, FreeRADIUS answering from a writable copy of its users file | after FreeRADIUS is changed to answer `203.0.113.2`, restarted, and the LNS clears the session, the CPE holds `203.0.113.2`, strongSwan's SA sits on it, ESP advances both ways, and `web` captures `lan-host`'s fetch from it |

The home-CPE lab (`spec-home-cpe-11`) runs the CPE every home-CPE scenario
shares, as a run-time net sysctl writer the way a deployed CPE writes its
devices' sysctls (`netSysctlWriter`): `test/interop-topology/cpe/ze-cpe.conf`, the model's conversion of
the invented `vyos.conf` with `conversion-record.md` beside it. The file holds
placeholders, never values: `<<SECRET:name>>` (filled from `lab-values`) and
`<<LAB:name>>` (issued by the run: a fresh P-256 CA with path length 0, the
`vpn.example.net` certificate with a P-256 key, the `cpe.lab.example.net`
certificate with the key algorithm the scenario declares, P-256 in SEC 1 or
Ed25519 in PKCS #8 for `mgmt-tunnel-ed25519`, and the laptop's X25519 public
key derived from its lab private key). The scenario's prepare
step renders it into the session scratch before any container starts, and
the CPE mounts the rendered file, so no scenario carries a CPE file of its
own: the access chain's scenarios below run it too. A scenario that needs a case the VyOS source cannot state inserts lab-only text into the rendered file at an anchor the file holds once (`cpeAddition`, `home_lab_render.go`), so `ze-cpe.conf` and its record stay the conversion: `access-up` adds a subnet left on the `dns-source` default, because a VyOS subnet with no `option name-server` converts to `source configured`. The lab adds a `lan` link (VLAN 194, no prefix: the CPE numbers it,
`br0` on `eth2`) and an `internet` link (VLAN 196, `198.51.100.0/24`) the LNS
routes, beside the access chain's `access` (VLAN 193) and `core` (VLAN 195);
`dns` (Knot, `192.0.2.53`) answers `vpn.example.net`. Ze resolves
`vpn.example.net` exclusively through the converted configuration's
`system name-server 192.0.2.53 { source-address auto; }` and never reads
`/etc/resolv.conf`; the prepare step mounts a decoy `resolv.conf` naming
`192.0.2.253` at `/etc/resolv.conf` (replacing Docker's `127.0.0.11`) so a
regression reading `/etc/resolv.conf` cannot resolve `vpn.example.net`.
`access-up` configures `resolv-conf-path /tmp/resolv.conf` and proves Ze's
opt-in output writer writes `192.0.2.53` alone. The converted configuration sets
`vpn ipsec unmatched bypass`, because VyOS installs no SPD catch-all and Ze's
defaults to discard, which would drop the CPE's own DNS and ping in the
clear. It names no `application-override`, so the default deny attaches
Ze's setsockopt guard, and the CPE holds `BPF` beside `NET_ADMIN`
(`capabilityBPF`, `internal/le/interoplab/topology/topology.go`): without it
the guard's map cannot be created and ze exits at startup. It also holds the
host's `/dev/net/tun` beside `/dev/ppp` (`convertedCPE`,
`register_home_lab.go`): a Child SA that receives UDP-encapsulated ESP makes
ze create the `ze-espform` TUN device, whose sysctls it writes under the same
run-time net sysctl grant. A `lan-client` dhcpcd node starts with
`net.ipv4.conf.default.promote_secondaries=1`, because dhcpcd's `if_init`
writes that sysctl for its interface when it reads anything else, and Docker's
`/proc/sys` is read-only. Every node beyond the
LNS flushes its `eth0`, so the links are its only path. The web and FTP
server and `lan-host` run `ze-topology-webftp` (Debian, busybox httpd,
vsftpd active-only, curl, bash), registered from
`test/interop-topology/home-lab/Dockerfile.webftp`; `wg-client` runs
`ze-topology-wireguard`, registered from the deployment proof's
`Dockerfile.wireguard`.
<!-- source: internal/le/interoplab/topology/register_home_lab.go -- homeLab, convertedCPE, dnsServer, swanResponder, wgClient -->
<!-- source: internal/test/labconfig/homecpe/render.go -- Render, issueLab -->
<!-- source: internal/le/interoplab/topology/home_lab_render.go -- preparePlan -->
<!-- source: internal/le/interoplab/topology/check_conversion.go -- checkConversion, homeCPEScenariosConverted -->

The config corpus renders the converted CPE through the same issuer and
placeholder substitution as the topology lab. Both readers use the lab values
and fresh certificate material. The corpus validates that rendered config,
rather than accepting or excluding its unresolved placeholders.
<!-- source: internal/component/config/cli/validate_corpus_test.go -- sweepContext.renderScenario -->
<!-- source: internal/test/labconfig/homecpe/render.go -- Render -->

The access chain is the first end-to-end proof that a subscriber's PPP
session crosses Ze's LAC (`relay ""`) and terminates on Ze's LNS: the LAC
terminates nothing, so LCP, CHAP and IPCP run between the CPE and the LNS
across the LAC's kernel channel bridge. Every value is invented: core
`192.0.2.0/24`, subscriber `203.0.113.1/32`, pool `100.64.0.0/24`, realm
`lab.example.net`. The three scenarios share one declaration
(`accessChain`) and the files under `test/interop-topology/access-chain/`:
the LAC configuration, which no scenario changes, and FreeRADIUS's
`clients.conf`, a `site-default` that adds a `ze_auth_log` line per answered
login (`mods-ze-auth-log`: the presence of a User-Password and a
CHAP-Password, the NAS-Identifier, the NAS-IP-Address and the request's
source), and the subscriber lab's `ze_detail` module mounted unchanged. Each
scenario directory carries what differs: the LNS configuration and
FreeRADIUS's `users`. The CPE is the home-CPE lab's (`convertedCPE`, with
the same prepare step), and since its bridge holds `eth2` it also joins link
`lan` (VLAN 197) with `lan-client`, a link needing two members;
`l2tp-lns-lcp-renegotiate-pppd` dials with pppd instead and has no `lan`, and the two `l2tp-lac-realm-relay-*` scenarios dial with two pppd subscribers to a third-party LNS and run no FreeRADIUS. FreeRADIUS joins the core link, so it runs
`ze-topology-freeradius`, the pinned release built with iproute2 for the
link's start wrapper. Each clause reads a different producer (vacuity trap
5), and the CPE's prestart flushes its eth0, so the session is its only path
to the LNS (trap 4). The LAC and the LNS start their captures in their
prestart, before their daemon, and the LNS's and FreeRADIUS's readiness gate
the next node's start. The interim waits the full 60 seconds: RFC 2869
Section 5.16 says of Acct-Interim-Interval "The value MUST NOT be smaller
than 60.", Ze clamps a received value to that floor and the `acct-interval`
leaf's range starts there. The scenarios need a Docker host running Ze's
kernel, with PPPoE, L2TP and PPPoL2TP (`spec-docker-hosts-run-the-ze-kernel`);
the core's kernel check refuses another.
<!-- source: internal/le/interoplab/topology/register_wholesale.go -- wholesaleChain, pppdSubscriber, realmRelayChain, xl2tpdLNS -->
<!-- source: internal/le/interoplab/topology/register_access_chain.go -- accessChain, dialChain, captureStart -->
<!-- source: internal/le/interoplab/topology/check_access.go -- checkAccessUp, checkAccessPool, checkAccessAccounting, waitResolvers -->
<!-- source: internal/le/interoplab/topology/register_images.go -- freeRADIUSLinkImage -->
<!-- source: internal/le/interoplab/topology/register_wholesale_accel.go -- wholesaleAccelChain, accelLNS -->
<!-- source: internal/le/interoplab/topology/check_wholesale_accel.go -- checkAccessWholesaleAccel, accelRenegotiationVerdict -->
<!-- source: internal/le/interoplab/topology/check_realm_relay.go -- checkRealmRelayAccel, checkRealmRelayXL2TPD, lacRealmSessionVerdict, strayRefusedVerdict, xl2tpdLNSVerdict -->
<!-- source: internal/le/interoplab/topology/register_pppoe_dhcpv6_pd.go -- pppoeDHCPv6PDScenario -->
<!-- source: internal/le/interoplab/topology/check_pppoe_dhcpv6_pd.go -- checkPPPoEDHCPv6PD, delegationVerdict -->
<!-- source: internal/le/interoplab/topology/check_pppoe_dhcpv6_pd_lan.go -- checkDelegatedLAN, advertisedLifetimesVerdict, zeroLifetimeVerdict -->
<!-- source: internal/le/interoplab/topology/check_vpn.go -- checkMgmtTunnelEd25519, swanAuthVerdict -->

`./le test integration interop-topology` runs every scenario;
`./le test integration interop-topology scenario <name>`, or
`TOPOLOGY_INTEROP_SCENARIO=<name>`, runs one. A checker that asks a Ze
node's CLI does so through `interoplab.ZeCLICommand`, the same argv the IPsec
lab sends, and that node's configuration serves the SSH account on
`127.0.0.1` port 2222. A node whose configuration is not the lab's own names
its account with `interoplab.ZeCLICommandAs`: the home CPE's converted
configuration serves user `admin` on port 22, its password read from
`test/interop-topology/cpe/lab-values`, and `access-up` asks it
`show interface pppoe-client` that way. The CPE's input ruleset admits SSH
only from its LAN, so that login dials the CPE's LAN gateway `192.168.50.1`
rather than loopback, and the builder sets `ze.ssh.insecure` for a
non-loopback host: the SSH client trusts an unknown host key only on
loopback, the lab seeds none, and the session still never leaves the
container. The access chain's checkers read the
LAC and the LNS through their REST surface instead (`POST /api/v1/execute` on `127.0.0.1` port 17012,
the `api-server` block its configurations carry), which answers the
`show l2tp` commands as JSON.

Images are registered by name in the core. Each suite registers the images it
builds from `init()` in its `register_images.go` (`interoplab.RegisterImage`),
under a name no other suite uses (the image's tag), and derives its own list
from the registry (`SuiteImages`, or `ResolveImages` where it also runs a
core registration such as `interoplab.FreeRADIUSImageName`). A topology node
names any registered image, and the suite resolves the names its plans use
once each, so an image another suite declares is built from that one
declaration. A name nobody registered is refused before any build, naming
the registered images; two registrations of one name panic at init, naming
both owners. FRR is not registered: its reference comes from each run's
environment.
<!-- source: internal/le/interoplab/topology/topology.go -- node, scenario, RunAt, scenarioPlan, zeNode, netSysctlWriter -->
<!-- source: internal/le/interoplab/topology/register_catalog.go -- scenarioDirectory, selectorVariable -->
<!-- source: internal/le/interoplab/imageregistry.go -- RegisterImage, SuiteImages, ResolveImages -->
<!-- source: internal/le/interoplab/zecli.go -- ZeCLICommand, ZeCLICommandAs, ZeCLILogin -->
<!-- source: internal/le/test/integration/gates.go -- interop-topology verb -->

### Typed checker operations

`checkers.go` is the complete scenario catalogue. Each operation identifies the
peer, exact command, required or forbidden evidence, proof for negative
assertions, and a bound. `check_engine.go` executes those operations through the
shared `CheckerLab` interface. FRR, BIRD, GoBGP, Ze, speaker logs, and kernel
state are all queried through explicit typed branches.

An absent value never proves a negative assertion by itself. The operation must
also name positive evidence that the query mechanism ran. Failed and empty
queries remain errors rather than becoming plausible empty protocol state.

That rule decides which command a negative assertion sends. `opBIRDRouteAbsent`
reads the whole table with `birdc show route`, and never `show route for
<prefix>`: BIRD answers a lookup for a network it does not hold with "Network
not found", and birdc exits 1. A lookup therefore fails in the exact state the
assertion exists to observe, and the failure is not absence. Ask a question the
peer answers in both states, then read the absence out of the answer.

A checker that reads a BGP attribute from BIRD reads BIRD 3's spelling. `birdc
show route ... all` prints each attribute on its own line as a tab, the
attribute's name, a colon, a space and the value (`ea_show`, `nest/rt-attr.c` at
v3.4.0), and the names are `proto/bgp/attrs.c`'s `bgp_origin`, `bgp_path`,
`bgp_next_hop`, `bgp_med`, `bgp_local_pref`, `bgp_community`,
`bgp_large_community`, `bgp_originator_id` and `bgp_cluster_list`. BIRD 2's
`BGP.as_path` family and its `Type: BGP univ` line are gone; BIRD 3 prints
`preference:`, `from:` and `source:` lines instead, and closes each route with
`Internal route handling values:`. An AS path is space-separated ASNs and a
community list is `(65001,100) (65001,200)`, as in BIRD 2. Captured from the lab
image on 2026-10-23, for an iBGP route reflected once:

```
10.77.0.0/24         unicast [b 17:15:20.935 from 10.99.0.3] * (100) [AS65020i]
	via 10.99.0.2 on eth0
	preference: 100
	from: 10.99.0.3
	source: BGP
	bgp_origin: IGP
	bgp_path: 65010 65020
	bgp_next_hop: 10.99.0.2
	bgp_med: 77
	bgp_local_pref: 250
	bgp_community: (65001,100) (65001,200)
	bgp_originator_id: 10.99.0.2
	bgp_cluster_list: 10.99.0.3
	bgp_large_community: (65001, 0, 1) (65001, 2, 3)
	Internal route handling values: 0L 2G 0S id 1
```
<!-- source: internal/le/interoplab/bgp/check_rfc_predicate.go -- birdASPathAttribute -->

Scenarios with non-linear behavior register a bespoke checker in
`specialCheckers` (`check_special.go`). Each one owes a named subtest in
`TestBespokeCheckerBranches` that drives its predicate in BOTH polarities: the
true case, and a false case written against one stated wrong reading, such as
two tokens matched across two log lines, a peer-originated event passing as a
received one, or an absence with no proof that the query ran.
<!-- source: internal/le/interoplab/bgp/bgp_test.go -- TestBespokeCheckerBranches -->

### Raw frame injection from inside a peer container

A checker that must put a hand-built Ethernet frame on a peer's wire, as that
peer, sends it with `interoplab.SendFrameInContainer`. The helper writes the
frame as a one-record pcap inside the named container and runs `tcpreplay`
there through `docker exec`, so the image MUST carry `tcpreplay`. Ze's BGP lab
image does, for the `isis-purge-reorig-frr` own-LSP purge, and so does the
PPPoE client image, for `pppoe-padr-replay`, `pppoe-pap-ze-ac` and the IPv6CP
replays.

The send runs in the container, never from the checker process. On a rootful
Docker daemon a container's network namespace belongs to root: an unprivileged
checker cannot open `/proc/<pid>/ns/net`, because the kernel's ptrace access
check refuses another user's process, and could not `setns` into it without
`CAP_SYS_ADMIN`. `docker exec` already runs inside the namespace and needs
neither.
<!-- source: internal/le/interoplab/sendframe.go -- SendFrameInContainer -->

### The octets FRR received from Ze

When FRR prints nothing for the attribute a check is about, read the bytes
instead. A scenario's `frr.conf` names `dump bgp updates <file>`, and FRR then
writes every UPDATE it receives to that file as MRT, octet for octet as Ze sent
it. The check runs `od -An -v -tx1 <file> | tr -d ' \n'` in the FRR container
and asserts on the hex. `bgp-prefix-sid-malformed-frr` does this for the
Originator SRGB TLV, which FRR parses and never shows. Its absence assertion
names two proofs: the NLRI of the UPDATE it judges, so that UPDATE is in the
capture, and a TLV Ze relays unchanged in another UPDATE, so the capture holds
attribute bytes at all.
<!-- source: internal/le/interoplab/bgp/names.go -- prefixSIDMalformedUpdateDumpHex -->
<!-- source: test/interop/scenarios/bgp-prefix-sid-malformed-frr/frr.conf -- dump bgp updates -->

### Querying Ze

`Ze.cli(command)` is the only way to ask the Ze daemon anything. It runs
`ze cli -c <command> --user ... --format json` inside the container.

Two properties of that line are load-bearing and neither is obvious.

`ze cli -c` rather than the verb form `ze show rib bgp`: `--user` and
`--format` are flags of `ze cli`, and the verb form has no slot for either.

`--format json` lowers to `| json`, and a row command then prints one of two
shapes, decided by the line as Ze reads it
(`docs/architecture/api/json-format.md`, "the chain's row-shaping steps under
`pipe`"):

| Line typed | Printed document |
|------------|------------------|
| no row-shaping pipe operation: `show bgp peer` | the rows alone, a bare array |
| a row-shaping operation, generic or the command's own: `show rib bgp \| received` | `{"routes":[...],"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"received"}]}`, with `show rib`'s counters (`routes-total`, `prefixes-total`, `routes-selected`) beside them: the rows under the command's envelope key and the chain that shaped them |

A `show rib bgp` line is always the second shape, because Ze reads it as
`show rib | limit protocol bgp` and records that `| limit` in the chain. The
received, advertised, sent-received and best rows all sit under `routes`. A
`| limit` typed after a view that replaces the rows, such as `| reason`, is
refused, so it comes first: `show rib bgp | limit prefix <p> | best | reason`.

A checker reads the second shape through `decodeZePipedRows`, which names the
operation it relies on and refuses a document whose chain lacks it. A bare
array carries no chain, so a reader that accepts one for such a line would pass
without proof that the scope reached the daemon. A checker relying on its own
`| limit` names it with its argument (`limit prefix <p>`), because the limit
that selects BGP is in the chain of every `show rib bgp` line.
`show rib bgp | sent-received | count` answers
`{"count":N,"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"sent-received"},{"op":"count"}]}`.

`decodeZeBGPRoutes` reads the BGP rows themselves. `prefix`, `family`,
`next-hop`, `hidden` and `hidden-reason` are core keys at the top of the row.
BGP's own facts, `peer`, `direction`, `best`, `stale` and `stale-level`, sit
under its `attributes`. `| best` answers one row per member path, so a checker
asks `attributes.best` for the winner. A row missing its `prefix`, its
`family`, its `attributes.peer` or its `attributes.direction` is an error, never
a row of another peer. The `| adj-rib-in` view answers the rows of
`bgp-adj-rib-in`, which are not this row.
<!-- source: internal/le/interoplab/bgp/ze_piped_rows.go -- decodeZePipedRows, decodeZeBGPRoutes, requireZeBGPRouteRows -->
<!-- source: internal/component/command/pipe.go -- collectPipeMeta, injectPipeMeta, unwrapSingleKeyArray -->
<!-- source: internal/component/command/tail_judgment.go -- CanonicalLine -->

The daemon starts an SSH listener only when its config asks for one
(`infraSetup`, `cmd/ze/hub/infra_setup.go`), and `ze cli` reaches the daemon over
SSH. No scenario `ze.conf` asks. The harness appends `ZE_CLI_CONFIG` -- the
listener plus the account it authenticates against -- to the RENDERED copy of
every `ze.conf` (`renderScenario`), so no scenario carries the boilerplate and
none can forget it. The native IPsec plan appends the same blocks in
`renderZeConfig` (`internal/le/interoplab/ipsec/ipsec.go`).

Rendered configurations stay under `tmp/interop-rendered` in the checkout.
Docker must share the checkout with its Linux VM. An unshared system-temp path
gives the container a directory instead of the configuration file.
IPsec and L2TP create private directories there even without an AI session ID.
<!-- source: internal/le/interoplab/lab.go -- RenderedConfigDirectory -->
<!-- source: internal/le/interoplab/ipsec/ipsec.go -- prepareScenario -->
<!-- source: internal/le/interoplab/l2tp/l2tp.go -- renderInitiatorConfig -->

**A Ze helper never converts a failed query into a plausible number.**
`Ze.rib_count` raises when the command fails or answers without a `routes-in`
field, because 0 is a legitimate RIB size and a failed query is not
(`ai/rules/evidence.md`). It returned 0 on failure until 2026-08-07 and three
separate faults hid behind that one number for three days
(`spec-fixit-test-harness-fail-open-guards`, guard 3). Write new Ze
helpers the same way.

**A checker asserts on the STRUCTURED answer, never on the rendered text.** The
IPsec suite asks with `show vpn ipsec | json` and decodes the list of SA
records (`zeIKESAs`, `internal/le/interoplab/ipsec/helpers.go`). The text
rendering is a table, and its column order follows the field names, so a
line-anchored `<field> <value>` regex over that table matches by accident. On
2026-09-06 one new field, `behind-nat`, took first place from `child-sa` in that
order. Every nested Child SA key moved off the line start, and
`child-rekey-narrowing`, `peer-reload-narrowing` and
`initiator-rekey-answer-narrows` went red with no daemon behavior changed.
<!-- source: internal/le/interoplab/ipsec/helpers.go -- zeIKESAs, assertNATVerdict, assertZeSelectors -->

The VPN withdrawal checker receives its phase from private named constants,
not from FRR output. An unknown internal phase is a `BUG` assertion; malformed
or unsupported external table data remains an ordinary rejected observation.
<!-- source: internal/le/interoplab/bgp/check_vpn_withdraw.go -- requireVPNWithdrawTable -->

**A number two readers print in two bases is normalized to one TYPE, and the
decode is typed.** The `dataplane-readback` scenario joins the SPI set
`show vpn ipsec dataplane sa | json` answers against the set `ip xfrm state`
prints in the same container. iproute2 writes an SPI as `0xc1a2b3c4` and Ze
answers a JSON number, so a string comparison is false for every SPI. The
checker decodes the Ze answer into a struct whose `spi` field is a `uint32`, and
parses the printed form to the same type. Decoding into `map[string]any` would
route the number through `float64`, which holds a uint32 today and says nothing
about the uint64 byte counter beside it.

**An agreement between two readers asserts NON-EMPTY before it asserts EQUAL.**
Two empty sets are equal, so a read-only comparison passes over a kernel that
holds nothing, which is what the dump answers with its whole body deleted.
`requireSameSPISet` refuses an empty side first and names which side was empty.
`requireSPISetChanged` refuses any old SPI that remains after rekey. The checker
polls through the bounded old-SA cleanup window until Ze and iproute2 agree on a
nonempty replacement set, and checks strongSwan's kernel against that set too.
RFC 7296 Section 2.8 permits overlap during rekey; overlap after cleanup fails.
<!-- source: internal/le/interoplab/ipsec/helpers.go -- decodeZeDataplaneSPIs, spiValues, requireSameSPISet, requireSPISetChanged -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkDataplaneReadback -->

The same scenario reads all four Child SA byte and packet counters as `uint64`
values and compares them with the directed lifetime-current records from
`ip -s xfrm state`. It samples before and after bidirectional traffic and requires
each counter to advance. A bounded one-way probe makes the directions differ,
so swapping inbound and outbound counters cannot pass on a symmetric ping.

<!-- source: internal/le/interoplab/ipsec/checkers.go -- requireZeCountersAdvanced, readbackAsymmetricTraffic, requireCounterAdvancement -->
<!-- source: internal/le/interoplab/ipsec/helpers.go -- readbackCounters, requireDirectedCounters -->
Dataplane observation also crosses the live operator surfaces. With the
Prometheus exporter enabled, the checker scrapes the installed-SA count and
clean drift gauge, deletes one kernel SA, and requires CLI drift, degraded
`show health`, and the corresponding gauge transition. It restores the kernel
state and waits for recovery. Removing the configured peer then removes both
the peer and interface-label series.
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkDataplaneMonitoring, requireLiveDataplaneHealth -->

An unreadable observation is induced inside the Ze scenario container by
temporarily setting only the daemon's soft `RLIMIT_NOFILE` to zero. The netlink library's
default handle opens a socket for each XFRM dump. A Python helper
finds the daemon as the one `ze` process whose parent pid in `/proc/<pid>/stat`
is tini, because `/proc/<pid>/task/<tid>/children` exists only with
`CONFIG_PROC_CHILDREN`, which Ze's runtime kernel does not set. The helper
opens and warms an HTTP connection before changing the limit, scrapes that same
connection until both dataplane metric families have no series, and restores
the original limit in `finally`. Reconnection is refused during the fault.
During the fault, live health must identify an unknown or unreadable dataplane;
the preceding known-drift diagnosis cannot satisfy that assertion. Restoring
the limit must restore both the drift diagnosis and the published drift gauges.
The checker requires published series before the fault and their return after
restoration, so an exporter that never publishes cannot satisfy the test.
This helper needs Python in the lab image; it changes no production backend.
<!-- source: internal/le/interoplab/ipsec/helpers.go -- unreadableDataplaneProbe, requireUnreadableDataplane -->

All session waiters use explicit bounds (default 90 seconds, override via
`SESSION_TIMEOUT`). The harness passes that value into the Ze container so a
compiled process helper can size its barriers against the same budget.
<!-- source: internal/le/interoplab/wait.go -- bounded wait -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- container environment -->

### A compiled process helper that fails

Scenario process personalities use the Go plugin SDK. A helper failure writes
the `ZE-OBSERVER-FAIL` sentinel to stderr and requests daemon shutdown. The
checker failure path reads the last 2,000 Ze log lines and appends that measured
cause when the sentinel is present.

An unreadable log is not a plugin verdict. `checkerFailure` retains the original
scenario assertion when the log read fails, so a Docker diagnostic cannot
replace the protocol failure that triggered it.

Ordered-checker failures include the selected IPv4 and IPv6 networks. A JSON
wait retains its last answer, and a pmacct failure captures the collector log
plus the last 80 msglog rows before container teardown. These diagnostics retain
the original assertion failure; they do not substitute a guessed route state.

<!-- source: internal/le/interoplab/bgp/helper.go -- runtimeFailure -->
<!-- source: internal/le/interoplab/bgp/check_engine.go -- checkerFailure -->
<!-- source: internal/le/interoplab/bgp/bgp_test.go -- TestCheckerFailureKeepsPrimaryCauseWhenLogsFail -->

The external SDK carrier `srv6-service-export-control` announces two VPN
services with different route targets and SRv6 SIDs. A destination's export
policy withholds RT 10 while permitting RT 20; the unfiltered control peer must
receive both SIDs. Both peers remain connected while the observer checks the
socket-write counters, and the filtered peer continues rejecting RT 10 after
its initial End-of-RIB. These are BGP export observations, not SRv6 dataplane
reachability evidence.
<!-- source: internal/test/fixture/srv6_service_export.go -- srv6ServiceExportControl -->

The BMP Route Monitoring collector also waits past initial End-of-RIB messages.
It completes only after a received-direction UPDATE carries the test prefix in
its announced IPv4 NLRI. A matching byte sequence in attributes, a withdrawal,
or an Adj-RIB-Out report cannot establish reception of that route.
<!-- source: internal/test/fixture/plugin_fixture_04_bmp.go -- monitoringPrefix04, bmpCollector04 -->

### Conditional MED observed by a foreign collector

`bgp-addpath-best-path-pmacct` retains its two-identifier baseline and adds a
separate prefix, `10.99.77.0/24`, with three sources. FRR sends A from AS65004
with MED0 and Router ID198.51.100.3. GoBGP sends B from AS65005 with MED50 and
Router ID198.51.100.2. The existing injector sends C from AS65004 with MED100
and Router ID198.51.100.1. All three are external, have one AS in their path,
and carry ORIGIN IGP. The checker reads the exact received attributes from
pmacct's latest Adj-RIB-In route, including the absence of AIGP and received
LOCAL_PREF; Ze explicitly configures their common preference base. Router ID is
carried by Peer Up, not Route Monitoring. The checker joins the route to its
preceding Peer Up using the BMP router, connection port, peer address, RIB view
and increasing collector sequence, and requires the expected ASN in both rows.
A Peer Down, a new Peer Up or a BMP stream restart invalidates the old route.
An earlier correct identifier cannot satisfy a route from a different epoch.

A removes C at MED, then B defeats A at Router ID. The checker requires B,
withdraws non-best A through FRR, requires C, restores A, and requires B again.
Before each change it checkpoints the collector's append-only log. The selection
query keeps pre-checkpoint Peer Up context and every epoch boundary, rejecting
snapshots beyond its 256-line bound rather than silently truncating them.
Only the newest route in the current Loc-RIB epoch may satisfy the assertion,
and its absolute file position must follow the checkpoint. A matching Peer Down,
stream reset or replacement Peer Up invalidates an earlier winner. AS_PATH,
NEXT_HOP and ORIGIN identify the source: the Loc-RIB reports carry MED as well,
and these three name the source whichever path won.
All four original baseline assertions run before and after the cycle.
<!-- source: internal/le/interoplab/bgp/check_med_pmacct.go -- checkMEDWholeSet, medWholeSetBaselineOperations -->
<!-- source: internal/le/interoplab/bgp/check_med_pmacct_selected.go -- waitMEDWholeSetSelected, readMEDWholeSetLocEpoch, medWholeSetSelectedCriteria -->
<!-- source: internal/le/interoplab/bgp/check_med_pmacct_epoch.go -- requireMEDWholeSetInput, medWholeSetSameEpoch, medWholeSetInputCriteria -->
<!-- source: test/interop/scenarios/bgp-addpath-best-path-pmacct/ze.conf -- peer inputs -->

### DelayOpen timing against native FRR

`bgp-delayopen-frr` keeps Ze and both FRR peers administratively held until a
bounded packet capture is active inside Ze's container. Native administrative
commands then release the peers; no relay or payload rewrite sits between them.
The fixture pairs a shorter Ze delay with a longer FRR delay to observe timer
expiry, and a longer Ze delay with a shorter FRR delay to observe early-OPEN
release. Both speakers must report Established.

The checker measures OPEN timing from each completed TCP handshake and checks
every observed connection, including losers. Each peer must have one surviving
connection with OPEN followed by KEEPALIVE in both directions. Missing bytes,
incomplete handshakes, truncation, capture drops or an unfinished capture
cannot prove that no premature OPEN was sent. Retained `wire.pcap` and
`proof.json` carry the wire history, configurations and native answers; retain
the suite's image-identity JSON alongside them. Opposite-initiator overlap is
reported only as a collision opportunity, not proof of an internal arbitration
order. The real-Peer tests retain that detailed ordering responsibility.

Timing uses each byte's first captured arrival. ACK and FIN boundaries must
already have complete payload coverage at their capture time; a later
retransmission or FIN cannot repair earlier evidence. Every packet needs a
nonzero capture timestamp, and timestamps must be monotone across both
directions of each complete address-and-port tuple. Independent connections
may have records with out-of-order timestamps because packets can be
timestamped and queued on different CPUs, as described in the
[libpcap timestamp manual](https://github.com/the-tcpdump-group/libpcap/blob/master/pcap-tstamp.manmisc.in).
The checker retains the original packet order and timestamps. Missing times
or a reversal within one connection refuse the timing proof, not the peer's
protocol behavior.
<!-- source: test/interop/scenarios/bgp-delayopen-frr/ -- native peer configuration -->
<!-- source: internal/le/interoplab/bgp/check_delayopen.go -- checkDelayOpenFRR, startDelayOpenCapture, stopDelayOpenCapture -->
<!-- source: internal/le/interoplab/bgp/check_delayopen_wire.go -- delayOpenHistory, judgeDelayOpen -->
<!-- source: internal/le/interoplab/bgp/check_packet_capture.go -- packetCaptureComplete -->

### The wait for an IRR list against FRR and BIRD

`bgp-filter-data-wait-frr` and `bgp-filter-data-wait-bird` check that Ze starts
no session before the peer's IRR list is stored
([peer lifecycle](https://github.com/ze-software/ze/blob/main/docs/architecture/behavior/peer-lifecycle.md)). Both passed on 2026-12-23 at
`1d37539d19`, on the Linux server, with a fast, a slow and a stopped IRR server.
The same day, both failed against that commit built with the wait taken out: Ze
sent its OPEN before the list was stored.

Each has a configured peer (AS 65001, `AS-V4ONLY`) and a listen-range member
(AS 65004, the prefixes of the AS itself). FRR uses one container for each. BIRD
holds both sessions, the member from 172.30.0.24. Both daemons propose a hold
time of 4 seconds, so Ze waits 2 seconds for a list after a daemon's OPEN.

| Phase | IRR server | What must be true |
|-------|------------|-------------------|
| Fast | Answers at once | Ze dials nothing and sends no OPEN before the list was answered. Both sessions then come up. |
| Slow | Paused until Ze closed a connection of each peer and the peer came back | Before the list was answered, Ze sent no BGP message, so no NOTIFICATION, and closed first, between half and all of the hold time after the daemon's OPEN. The daemon connected again by itself. Both sessions come up once the list is answered. |
| Unreachable | Stopped | Each daemon connects again and again, and Ze closes each connection in the same way. No session comes up. `show bgp peer` gives the configured peer `filter-data-wait`, the server that did not answer, and the `update irr` command. |

After the fast and slow phases, Ze must hold the route inside each list and not
the one outside it. The daemon's own UPDATE in the capture proves that it
announced the second route.

One capture for each phase holds the BGP and the IRR traffic, so both have one
clock. A capture that lost a packet proves nothing and fails the phase. The slow
phase also fails when Ze gives up on its query, which it does after 10 seconds.
The scratch directory of the session keeps the three captures and `proof.json`.
<!-- source: test/interop/scenarios/bgp-filter-data-wait-frr/ -- Ze and FRR configuration -->
<!-- source: test/interop/scenarios/bgp-filter-data-wait-bird/ -- Ze and BIRD configuration -->
<!-- source: internal/le/interoplab/bgp/check_filter_data_wait.go -- checkFilterDataWait -->
<!-- source: internal/le/interoplab/bgp/check_filter_data_wait_wire.go -- requireFilterWaitFast, requireFilterWaitSlow, requireFilterWaitUnreachable, filterWaitAnnounced -->
<!-- source: internal/le/interoplab/bgp/check_filter_data_wait_predicate.go -- requireFilterWaitReason, judgeFilterWaitTable -->
<!-- source: internal/le/interoplab/bgp/prepare_registry_servers.go -- addRegistryServers -->

### The End-of-RIB of a restarted Ze against FRR and BIRD

`bgp-gr-restart-marker-order-frr` and `bgp-gr-restart-marker-order-bird` restart Ze
beside a neighbor that keeps its routes (RFC 4724 Section 4). They check that the
End-of-RIB of Ze follows its last route. Both passed on 2026-12-30 on Linux (amd64).

| Role | Who | What it does |
|------|-----|--------------|
| Source, AS 65004 | A speaker at .10 | Gives Ze 3,000 prefixes and an End-of-RIB, in each session |
| Ze, AS 65001 | The daemon under test | `fib { kernel { } }`, graceful restart on both peers, no `update-delay` |
| Helper, AS 65002 | FRR at .3 or BIRD at .4, in its default helper mode | Starts with its session to Ze disabled |
| Sink, AS 65006 | A speaker at .11, connected to the helper alone | Records every announcement and withdrawal in the order of the wire |

The checker lets the helper connect only when Ze and its kernel hold the whole table.
So Ze owes every route when the session comes up, in both sessions.

| Claim | Where it is read | What makes it red |
|-------|------------------|-------------------|
| The helper has all routes when the End-of-RIB arrives | The TCP stream from Ze to the helper: each prefix, then one marker, then only the prefix that the source adds later | A marker in front of a route, a second marker, or none |
| Ze restarted as planned | The exit status 75 of the process | A crash, a kill or a stop |
| The routes stayed in the kernel | `ip route show` for the routes of Ze, while Ze is down | One route is missing |
| Ze says so | The Restart State and the Forwarding State bit of its OPEN: clear at the first start, set after the restart | Either bit differs |
| The helper retained the routes as stale | Its own answers while its session with Ze is not Established. It lists every route. FRR marks each path `stale`. BIRD has no mark for a route, and says `Neighbor graceful restart active` for the protocol | A route is missing or, in FRR, not marked. BIRD does not say it |
| Only the End-of-RIB removed the dropped prefix | The helper withdraws it at the sink, and the stream from Ze has no withdrawal | The prefix stays, or Ze withdraws it itself |
| Nothing else was lost | The record of the sink over the whole run | A withdrawal of any other prefix, also one that is announced again at once |
| The routes came through Ze | The AS_PATH of each route at the sink, `65002 65001 65004` | Another path |

Three details carry the proof:

- **The container outlives Ze.** The kernel routes end with the network namespace of the
  container. So a small supervisor in the container starts Ze again, and the checker says
  when. `ni-bgp-frr` restarts the container instead, and does not look at the Forwarding
  State bit.
- **The source drops its prefix while it has no session.** Ze then never held a route for
  it after the restart, and has nothing to withdraw.
- **A fence ends the run.** When the sink has read the withdrawal, the source announces
  10.80.0.0/24. A record that holds it is later than what the End-of-RIB made the helper
  send.

The Forwarding State bit is set from the configuration and the window of the planned
restart (`preservesForwardingState`, `applyRestartStart`). It would also be set when the
routes were gone, so the scenario reads the kernel itself.
Without the bit (`SetFBit` taken out of `peer_gr_flags.go`) FRR drops the retained routes
when the session is up again, and withdraws a prefix at the sink that the source still
announces.

The order is a race in a Ze that does not wait: the marker can still come last by chance.
In practice it does not. With the wait for the first routes taken out of
`peer_initial_sync.go`, three of three runs were red against each helper, at the first
session: the marker came before all 3,000 prefixes. The functional test
`end-of-rib-follows-table` makes the same defect certain, with a neighbor that stops
reading. The scratch directory of the session keeps both captures.
<!-- source: test/interop/scenarios/bgp-gr-restart-marker-order-frr/ -- Ze, FRR and speaker configuration -->
<!-- source: test/interop/scenarios/bgp-gr-restart-marker-order-bird/ -- Ze, BIRD and speaker configuration -->
<!-- source: internal/le/interoplab/bgp/register_gr_marker_order.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_gr_marker_order.go -- checkGRMarkerOrder, grMarkerRun.steps -->
<!-- source: internal/le/interoplab/bgp/check_gr_marker_order_predicate.go -- decodeGRMarkerWire, requireGRMarkerOpen, requireGRMarkerOrder, requireGRMarkerSink, requireGRMarkerKernel, requireGRMarkerFRRStale, requireGRMarkerBIRDActive -->
<!-- source: internal/le/interoplab/bgp/prepare_gr_marker_order.go -- grMarkerSupervisor, prepareGRMarkerOrder -->
<!-- source: internal/le/interoplab/bgp/speaker_gr_marker.go -- runGRMarkerSource, runGRMarkerSink -->
<!-- test: internal/le/interoplab/bgp/check_gr_marker_order_test.go TestGRMarkerOrderWire, TestGRMarkerSinkRecord, TestGRMarkerDaemonAnswers -->

### Ze as the helper of FRR and BIRD

`bgp-gr-helper-timers-frr` and `bgp-gr-helper-timers-bird` kill a neighbor of Ze twice
and measure how long Ze keeps its routes (RFC 4724 Section 4.2, RFC 9494 Section 4.2).
Both passed on 2026-12-30 on Linux. With Ze broken on purpose they failed the same day: the
FRR one without the limit of `max-stale-time`, and the BIRD one when a retained route was not
sent under its lease. On 2026-12-31 the BIRD one also failed when Ze ended `end-of-rib-wait`
after 5 seconds: at assertion 9 the silent neighbor had lost 10.88.1.0/24.

| Role | Who | What it does |
|------|-----|--------------|
| Restarting neighbor, AS 65002 | FRR at .3 or BIRD at .4 | Announces three prefixes. Its second start is a graceful restart (`bgpd -K`, `bird -R`) with another configuration |
| Second source, AS 65004 | A speaker at .10 | Offers 10.88.3.0/24 too, with a shorter path, and withdraws it when the checker asks |
| Client of `bgp-rs`, AS 65006 | A speaker at .11 | Records what Ze sends it |
| Client of `bgp-rr`, in the AS of Ze | A speaker at .15 (`speaker3-args`) | The same |

| Claim | Where it is read | What makes it red |
|-------|------------------|-------------------|
| While the neighbor is down, the second source withdraws the shared prefix, and both clients keep it through the retained route | The records of both clients: the path of the neighbor again, and no withdrawal | A withdrawal, also one that is repaired at once |
| A neighbor that is back in time and silent keeps its stale routes past its Restart Time | `show rib bgp \| received` 130 seconds after the loss, with the session up and no second End-of-RIB | A route is gone |
| The End-of-RIB removes the route that was not sent again, and no other one | The received routes of Ze, and both records up to a fence | The dropped prefix stays, or another one is withdrawn |
| The long-lived routes go at `max-stale-time` (20 seconds) and not at the 3,600 that the neighbor announced | The time from the loss to the first answer without them, and the log line of `bgp-gr` at each loss | They go before 30 seconds, stay past 75, or a loss has no line that names both times |

Both daemons are made to wait by a neighbor at 172.30.0.99 that does not exist. The wait
is 180 seconds, longer than the Restart Time of 120. The second configuration announces a
Restart Time of 10 seconds, which counts at the second loss. A daemon that does not wait
sends its End-of-RIB too early, and the checker says that nothing is proven.
<!-- source: test/interop/scenarios/bgp-gr-helper-timers-frr/ -- Ze, FRR and speaker configuration -->
<!-- source: test/interop/scenarios/bgp-gr-helper-timers-bird/ -- Ze, BIRD and speaker configuration -->
<!-- source: internal/le/interoplab/bgp/register_gr_helper_timers.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_gr_helper_timers.go -- checkGRHelperTimers, grHelperRun.steps -->
<!-- source: internal/le/interoplab/bgp/check_gr_helper_timers_predicate.go -- requireGRHelperClient, requireGRHelperUp, requireGRHelperLongLived, requireGRHelperGone, requireGRHelperLimit, requireGRHelperLoweredLog -->
<!-- source: internal/le/interoplab/bgp/prepare_gr_helper_timers.go -- prepareGRHelperTimersFRR, prepareGRHelperTimersBIRD, addThirdSpeaker -->
<!-- source: internal/le/interoplab/bgp/speaker_gr_helper.go -- runGRHelperSource -->
<!-- test: internal/le/interoplab/bgp/check_gr_helper_timers_test.go TestGRHelperClientRecord, TestGRHelperSessionRows, TestGRHelperLimit, TestGRHelperLoweredLog -->

### What Ze does after its own restart, beside FRR and BIRD

Five scenarios restart Ze with no `update-delay` written (RFC 4724 Sections 3 and 4.1).
All five passed on 2026-12-30 on Linux. They use the supervisor, the captures and the source
of the marker scenarios above. `bgp-gr-default-deferral` failed as wanted on 2026-12-31, with
a Ze that does not wait by default: at assertion 5 Ze had sent FRR an UPDATE while BIRD was
still held down. The first line of that failure says that the wait for the End-of-RIB of FRR
timed out. The marker had arrived, and `last verdict` in the same message names the cause. The
inventory below has the state of the other four.

| Scenario | How Ze ends | What the neighbor does |
|----------|-------------|------------------------|
| `bgp-gr-restart-state-planned-frr`, `-bird` | `request restart`, with a Restart Time of zero | Restarts at the same time, FRR with `-K` and BIRD with `-R` |
| `bgp-gr-restart-state-crash-frr`, `-bird` | SIGKILL, and in the next run SIGTERM | Keeps the routes of the killed Ze |
| `bgp-gr-default-deferral` | `request restart` | FRR and BIRD are both neighbors, and BIRD connects last |

In the first four the checker freezes the source while Ze starts. Ze then waits for the
End-of-RIB of the source and sends nothing. So what the neighbor does in that time is an
answer to the OPEN of Ze alone.

| Claim | Where it is read | What makes it red |
|-------|------------------|-------------------|
| Ze says that it restarted, and that it kept no forwarding state | Its OPEN, and what the neighbor printed of it. FRR: `rBit` and `fBit`. BIRD: `Restart recovery` and `AF preserved:` | Either bit differs, on the wire or at the neighbor |
| The neighbor does not wait for Ze | Its routes and its End-of-RIB arrive within 60 seconds of its OPEN, before any UPDATE of Ze | It waits. BIRD in recovery does so when the Restart State bit is clear. In the planned restart, an OPEN of the neighbor without both bits is red too: it was then not started as a restarting router |
| After a crash, the neighbor drops the routes it kept | Its table holds none of them, while `show bgp update-delay` says that Ze still holds back | It keeps them until the End-of-RIB, as with a set Forwarding State bit |
| Both sides converge | The table of the neighbor, and the number of routes Ze selected, once the source runs again | A route is missing on either side |
| The neighbors end the wait of Ze, in all five scenarios | `show bgp update-delay` after the neighbor got the routes: not holding, released, reason `converged` | Another reason, such as `max-delay`: the default bound ended the wait |
| A restarted Ze waits by default | `show bgp update-delay`: holding, 120 seconds, the default | No hold, or another bound |
| No neighbor gets an UPDATE before both sent their End-of-RIB | One capture of both sessions, on one clock | A route or an End-of-RIB of Ze that comes earlier |
| Each neighbor gets only the final choice of Ze | Every announcement of Ze to it, with its AS_PATH, and its table | A route that lost, also for a moment |

BIRD connects last in `bgp-gr-default-deferral` because FRR sets the Restart State bit for
120 seconds after any start. Ze does not wait for a neighbor that says it restarted.

The FRR variant of the planned restart needs an FRR that stops waiting for a neighbor whose
OPEN has the Restart State bit. The Facts say that it does once the session is up, and the
run of 2026-12-30 agrees. An FRR that waits all the same is red: the checker finds no
End-of-RIB of FRR in time.
<!-- source: test/interop/scenarios/bgp-gr-restart-state-planned-frr/ -- Ze, FRR and speaker configuration -->
<!-- source: test/interop/scenarios/bgp-gr-restart-state-planned-bird/ -- Ze, BIRD and speaker configuration -->
<!-- source: test/interop/scenarios/bgp-gr-restart-state-crash-frr/ -- Ze, FRR and speaker configuration -->
<!-- source: test/interop/scenarios/bgp-gr-restart-state-crash-bird/ -- Ze, BIRD and speaker configuration -->
<!-- source: test/interop/scenarios/bgp-gr-default-deferral/ -- Ze, FRR and BIRD configuration -->
<!-- source: internal/le/interoplab/bgp/register_gr_restart_state.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_gr_restart_state.go -- checkGRState, grStateRun.plannedSteps, grStateRun.crashSteps, grStateRun.afterStart -->
<!-- source: internal/le/interoplab/bgp/check_gr_restart_state_predicate.go -- grStateSessionOf, requireGRStateNeighborRestarted, requireGRStateNeighborFirst, requireGRStateHold, requireGRStateReleased, grStateFRRFlags, grStateBIRDFlags -->
<!-- source: internal/le/interoplab/bgp/check_gr_default_deferral.go -- checkGRDefaultDeferral, grDeferralRun.steps -->
<!-- source: internal/le/interoplab/bgp/check_gr_default_deferral_predicate.go -- requireGRDeferral, requireGRDeferralChoice, requireGRDeferralTable -->
<!-- source: internal/le/interoplab/bgp/prepare_gr_restart_state.go -- prepareGRStatePlannedBIRD, prepareGRDefaultDeferral -->
<!-- test: internal/le/interoplab/bgp/check_gr_restart_state_test.go TestGRRestartStateWire, TestGRRestartStateRead, TestGRRestartStateTables, TestGRRestartStateHold, TestGRRestartStateReleased, TestGRDefaultDeferralWire, TestGRDefaultDeferralTables -->

### What a helper keeps of a restarted Ze, by its Forwarding State bits

`bgp-gr-restart-bits-frr` and `bgp-gr-restart-bits-bird` restart Ze six times beside one
helper (RFC 4724 Section 4.2, RFC 9494 Section 4.2). Both passed on 2026-12-30 on Linux. They
use the supervisor, the captures and the frozen source of the scenarios above.

With Ze broken on purpose they failed the same day, each time at the assertion that the break
is for. All but one of the breaks ran against one helper only:

| What was broken in Ze | Helper | Assertion | What the checker found |
|-----------------------|--------|-----------|------------------------|
| `forwarding-state-always` sets no bit | FRR | 2 | FRR read the bit as clear |
| Ze does not hold back after its restart | BIRD | 9 | The first UPDATE of Ze came before the End-of-RIB of BIRD |
| The End-of-RIB does not wait for the first routes | FRR | 12 | All 3,000 prefixes were missing before the End-of-RIB |
| An early refresh is not answered after the End-of-RIB | BIRD | 28 | No BoRR after the End-of-RIB |
| The bit is not set in code 71 | FRR | 39 | IPv4 unicast had a clear bit in code 71 |
| The bit does not depend on the family | BIRD | 39 | FlowSpec and EVPN had the bit too |
| Code 64 lists the families of `long-lived` alone | FRR | 45 | The wait of Ze had ended at `max-delay` before the routes were gone |
| The bit is lost in the OPEN after a restart | FRR and BIRD | 10 | The helper had dropped all 3,000 prefixes |
| The bit is set for IPv4 unicast without `forwarding-state-always` | BIRD | 26 | The wait of Ze had ended at `max-delay` before the routes were gone |
| The bit is clear although the kernel kept the routes | FRR | 37 | FRR had dropped all 3,000 prefixes |

For the last three the checker was changed too: it did not read the bits at the helper, so
that the table of the helper alone had to show the fault.

Ze has two configurations. With `ze.conf` it runs no FIB writer. With `ze-kernel.conf` it
runs `fib { kernel { } }`, and lists FlowSpec and EVPN beside IPv4 unicast.

| Start | How the run before ended | The configuration | What the helper does while Ze holds back |
|-------|--------------------------|-------------------|------------------------------------------|
| 1 | The first start | `ze.conf`: `forwarding-state-always [ ipv4/unicast ]`, a Restart Time of 300 seconds | It gets the routes |
| 2 | SIGKILL | The same | Keeps every route |
| 3 | `request restart` | The same | Keeps every route |
| 4 | `request restart` | Without the `forwarding-state-always` line | Drops every route, and asks for a refresh |
| 5 | `request restart` | `ze-kernel.conf`: `short-lived { restart-time 0; }` beside `long-lived` | Not read, and the OPEN of Ze is not judged either. This start fills the kernel, so that the next stop can record its routes |
| 6 | `request restart`, and the source drops one prefix | The same | Keeps every route, the dropped one too |
| 7 | `request restart` | Without the `short-lived` line of the helper | Drops every route |

In starts 2, 3, 4, 6 and 7 the checker reads the table of the helper after the End-of-RIB
of the helper came, and before Ze sent any UPDATE. The helper has then acted on the OPEN of
Ze, and on nothing else.

| Claim | Where it is read | What makes it red |
|-------|------------------|-------------------|
| Ze sets the bit of each family as its configuration says, and for IPv4 unicast after a planned restart with every route still in the kernel. A family listed in both codes 64 and 71 has the same bit in both | Its OPEN, at every start but 5: the Restart State bit, the Restart Time, the families and their bits. At starts 1 to 4 and 6 the helper also prints the bits of IPv4 unicast | A bit, a family or the Restart Time differs |
| No FIB writer runs with `ze.conf` | `ip route show` for the routes of Ze, at the first start. Starts 2 to 4 have the same `fib` configuration. The same listing holds the table at start 5 | One route of Ze |
| With the bit, the helper keeps the routes until the End-of-RIB | Its table, read twice, with `show bgp update-delay` still holding afterwards. Then the stream from Ze: every prefix, one End-of-RIB, no withdrawal | A route is gone, or Ze sends its End-of-RIB before a route |
| In start 6 the End-of-RIB removes the long-lived route that was not sent again | The dropped prefix is in the table before the End-of-RIB and not after it, and Ze sent no withdrawal | The prefix goes earlier, stays, or Ze withdraws it |
| Without the bit, or with no family in code 64, the helper drops the routes at the return | Its table holds none of them while Ze holds back | It keeps one |
| A refresh that the helper asks for before the End-of-RIB is answered after it (RFC 7313 Section 4) | The capture of start 4: the request, then from Ze the table, the End-of-RIB, BoRR, the table and one EoRR. A second BoRR before the first route is right: `bgp-rib` can send one to learn that the End-of-RIB left, and then starts the answer with a new one | BoRR, EoRR or a route of the answer comes before the End-of-RIB or is missing, a BoRR comes after a route or the EoRR of the answer, a second EoRR comes, or the capture has no request |

The two dropping starts differ from the start before them in one line of the configuration.
The checker removes that line while Ze is down. So the helper kept the routes under the
capabilities of the run before, and what it does at the return follows from the new OPEN.
No run reads what a helper keeps of a Ze that had `long-lived` alone before the restart. The
Facts say that FRR keeps nothing then, and BIRD keeps the routes until the session is back.

At start 7 the checker does not ask the helper for the bits. BIRD prints none when code 64
lists no family, and FRR prints an unlisted family as one with a clear bit.

FRR keeps long-lived routes only because `frr.conf` has `bgp long-lived-graceful-restart
stale-time 3600`. BIRD needs no such statement. Both keep routes because the end of Ze closes
the TCP connection and sends no NOTIFICATION, after a kill as after `request restart`.

`birdc "reload bgp in ze_peer"` and `clear bgp ipv4 unicast <ze> soft in` make the helper send
the request, also before the End-of-RIB of Ze (Facts). Without a request in the capture the
checker says that nothing is proven.
<!-- source: test/interop/scenarios/bgp-gr-restart-bits-frr/ -- Ze, FRR and speaker configuration -->
<!-- source: test/interop/scenarios/bgp-gr-restart-bits-bird/ -- Ze, BIRD and speaker configuration -->
<!-- source: internal/le/interoplab/bgp/register_gr_restart_bits.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_gr_restart_bits.go -- checkGRRestartBits, grBitsRun.steps, grBitsRun.returned -->
<!-- source: internal/le/interoplab/bgp/check_gr_restart_bits_predicate.go -- requireGRBitsOpen, requireGRBitsNoKernelRoute, requireGRBitsRoutes, requireGRBitsRefresh -->
<!-- source: internal/le/interoplab/bgp/prepare_gr_restart_bits.go -- prepareGRRestartBits -->
<!-- test: internal/le/interoplab/bgp/check_gr_restart_bits_test.go TestGRRestartBitsOpen, TestGRRestartBitsRefresh, TestGRRestartBitsRead, TestGRRestartBitsRoutes, TestGRRestartBitsKernel, TestGRRestartBitsPrepare, TestGRRestartBitsTableChange -->

### Scenario Inventory

The suite has grown to over 100 scenario directories in `test/interop/scenarios/`. The table
below lists the core BGP scenarios (01-37); beyond these, the suite also covers route
reflection, policy import/export, RPKI origin validation, BMP monitoring
(`bmp-locrib-pmacct` puts Ze's RFC 9069 Loc-RIB feed in front of pmacct and requires
pmacct to print the configured Peer AS, the configured Peer BGP ID, the `global`
VRF/Table Name TLV and reason code 6 on the Peer Down; `bmp-locrib-receiver-frr`
turns the direction around, so FRR's `bmpd` drives Ze's BMP receiver and
`show bmp | peers` must report the third party's Loc-RIB peer and its address
family; `bgp-addpath-best-path-pmacct` has the raw injector announce one prefix
under two ADD-PATH identifiers, MED 10 then MED 50, and requires pmacct's reading
of the Loc-RIB stream to carry the MED 10 best and never the MED 50 path, told
apart by their AS_PATHs, which name each path whatever else the row carries
(the Loc-RIB rows carry MED as well). Ze also advertises its best to its BGP
peers, but an Adj-RIB-Out row says what one peer was sent, and the Loc-RIB feed
is where a foreign implementation reads the election itself), an RFC 8277 labelled withdrawal
(`bgp-labeled-withdraw-compatibility-frr` has the raw injector announce 10.10.0.0/24 under
label 100 and 10.11.0.0/24 under label 101 in ipv4/mpls-label, then withdraw 10.10.0.0/24 alone
with the Compatibility value 0x800000 in the label field. FRR, fed through bgp-rs, must hold both
routes, then lose 10.10.0.0/24 with exactly one logged withdrawal while the injector session stays
Established. The checker then stops the injector, FRR must lose 10.11.0.0/24 through bgp-rs's
peer-down withdrawals, and its log must still hold one withdrawal of 10.10.0.0/24. bgp-rs relays
the withdrawal's bytes unchanged, so FRR losing the route alone cannot tell whether Ze read it:
Ze's reading decides what bgp-rs keeps in its route inventory, and a misread withdrawal leaves
10.10.0.0/24 there to be withdrawn a second time at peer down), PATHS-LIMIT,
max-prefix cease, a reload of the global router-id (`bgp-reload-global-router-id`
starts Ze with 10.255.0.1, reloads it to 10.255.0.2, and requires BIRD, a static
peer, and FRR, which Ze adds after the reload with `create bgp peer`, each to
report 10.255.0.2 as Ze's BGP Identifier), GTSM (`bgp-gtsm-frr` for the session, and `gtsm-related-icmp-ttl`
for RFC 5082 Section 3's related ICMP messages: FRR's kernel reads the hop limit of an
ICMPv6 error ze's kernel generates about the session, and its TCPMinTTLDrop counter is
what goes red when ze's host-route metric is absent), AS112, the RFC 7454 Section 9 transit leak
(`bgp-path-asn-leak-frr` gives FRR two prefixes that differ only in their AS_PATH, and requires
ze to drop the one reached through a listed transit ASN, keep the other, and keep the session),
an import prefix-list over multiprotocol UPDATEs (`bgp-policy-modify-mp-frr`: the raw injector
sends each case as one UPDATE, an IPv6 MP_REACH_NLRI with one prefix kept and one refused, IPv4
unicast inside MP_REACH_NLRI, an all-refused MP_REACH_NLRI, and thirty kept /64s with one refused
so the rebuilt attribute is 291 octets, then an MP_UNREACH_NLRI for the kept /48; FRR, behind
the OPEN-only relay at .11, must hold exactly the kept prefixes and lose the withdrawn one, and
the relay's capture of Ze's frames must show the extended-length MP_REACH_NLRI and no
MP_REACH_NLRI without NLRI),
next-hop self under `local ip auto` (`bgp-nexthop-self-local-auto-frr` configures no local
address toward FRR, and requires FRR to hold both ze's own route and a route relayed from a raw
injector with NEXT_HOP 172.30.0.2, ze's connected endpoint, never the injector's 172.30.0.9),
ADD-PATH re-advertisement (`bgp-addpath-readvertise-collision-frr`
proves a receiver keeps two paths whose sources both chose one Path Identifier, and
`bgp-addpath-rail-agreement-speaker` proves the live forward and the peer-up replay emit the same
bytes for one path), the RFC 6793 mixed-width relay
(`as-path-mixed-width-relay-frr` gives ze a route from a two-octet injector whose AS_PATH carries
AS_TRANS and whose AS4_PATH carries the real four-octet AS number, and requires FRR to report that
AS number and never 23456; `as-path-prepend-two-octet-peer` turns the direction around, so ze's own
non-mappable AS is prepended toward an FRR that refused the four-octet AS capability), the
RFC 9774 AS_SET deprecation (`bgp-rfc9774-as-set-frr` has the raw injector announce a route whose
AS_PATH holds an AS_SET and then a clean control, and Ze originate a static route with a configured
AS_SET and then its clean twin; FRR, running `no bgp reject-as-sets` so it would keep a set, must
hold both clean prefixes and neither set prefix, and Ze's own `show rib bgp` must hold the control
and not the injected set route, because the send guard alone already keeps a relayed set off FRR
and only Ze's own RIB can show the receive half), the
RFC 6368 ATTR_SET under RFC 9774 (`bgp-attr-set-included-as-set-frr-bird` has the raw injector
announce a route whose ATTR_SET carries an included AS_PATH holding an AS_SET, then one whose
included AS_PATH holds AS 0, then a clean control; RFC 9774 binds only the UPDATE's own paths, and
FRR's `bgp_attr_unknown` and BIRD's `bgp_decode_unknown` keep code 128 opaque, so FRR and BIRD
must both hold the set route, FRR's MRT capture of what Ze sent must hold the included AS_SET
segment, and neither peer nor Ze's RIB may hold the AS 0 route, which Ze treats as withdrawn), the
RFC 9774 Section 3 operator override (`bgp-as-set-accept-frr` has FRR and frr-sink each build a
summary-only as-set aggregate and send it to Ze, FRR to a peer with `session as-set accept` and
frr-sink to a twin peer without it; each router's own table must show the set, Ze's RIB must hold
both control routes and the accepted aggregate with its set member, and must not hold the twin's
aggregate, which the receive verdict line shows Ze treated as withdrawn; with the accept path forced
off the run fails at the RIB wait, the accepted aggregate never arriving), the
RFC 8669 Section 6 repeated Prefix-SID TLV (`bgp-prefix-sid-duplicate-tlv-frr` gives ze an SRv6
L3VPN route whose Prefix-SID carries the SRv6 L3 Service TLV twice, and requires FRR, whose own
parser refuses a repeated type-5 TLV, to hold the route with the first SID only), the
RFC 8669 Sections 3.1, 4.1 and 6 / RFC 9252 Section 7 malformed Prefix-SID matrix
(`bgp-prefix-sid-malformed-frr` sends IPv4 labeled-unicast routes carrying a 6-octet Label-Index TLV
and an Originator-SRGB-only Prefix-SID that Ze must attribute-discard, a valid Label-Index control,
and an IPv4 VPN route whose overrunning SRv6 L3 Service TLV Ze must treat-as-withdraw; FRR 10.3.1
checks Label-Index TLV length on every family including IPv4 VPN and answers a 6-octet Label-Index
TLV with NOTIFICATION 3/5 (Attribute Length Error), whereas RFC 8669 Section 3.1 requires ignoring
Label-Index off labeled unicast, so Ze keeps RFC 8669 Section 3.1 MUST-ignore, the scenario's VPN
control frame carries a valid SRv6 L3 Service TLV without Label-Index, and the ignored-off-LU case
is proved in `test/plugin/prefixsid-malformed-receive.ci`), the
Software Version capability (`frr-software-version` holds two sessions to one FRR: peer `legacy`
sends the length-prefixed form over IPv4 and peer `draft` the draft's bare form over IPv6, and both
must reach Established with FRR showing ze's whole version, because FRR 10.7.1 reads either form to
the same string; the run therefore no longer shows which form ze sent, which rests on ze's
`softver` unit tests), the refused OPEN
(`bgp-as-migration-local-as`, where FRR answers ze's first OPEN, AS 65001, with OPEN Message
Error/Bad Peer AS before the migration AS 65002 brings the session up, requires ze's log to carry
the one WARN `notification received` line naming that 2/2 in OPENSENT or OPENCONFIRM), the
RFC 9072 Section 2 boundary (`bgp-open-extended-params-boundary-frr` pads ze's capabilities to 254
octets with a 200-octet hostname, so the Optional Parameters field is 256 octets and must take the
extended form, and requires FRR to reach Established and report a prefix of that hostname), and full
IS-IS (auth, convergence, dual-stack, LAN DIS,
P2P, redistribution) and OSPFv2/OSPFv3 (auth, BFD, TE, LFA/TI-LFA, graceful restart,
segment routing, opaque LSAs, stub/NSSA, virtual links, and more) interop families.

`ospf-stub-nssa-frr` observes Ze's **first** NSSA exchange, not a replacement
adjacency. Its startup wrapper waits for tcpdump's activated `eth0` packet
socket before executing Ze, so even a startup-only Type 5 flood is in scope.
The original configuration still omits `default-originate`. Native FRR must
reach Full and hold the exact selected, installed OSPF default through Ze.
The complete Ethernet capture must independently contain both peers' NSSA
Hellos and initial database descriptions, Ze's matching border-router LSA,
and its non-MaxAge Type 7 default. Every outbound update is checked for Type 5;
FRR's empty external database alone cannot prove no flood, because FRR
discards incoming Type 5 LSAs in an NSSA.

The observation window is intentionally bounded at 120 seconds. The lab image
explicitly installs GNU coreutils 9.11-r0; its fixed `/usr/bin/timeout` owns
and joins tcpdump after SIGINT. Only the normal timeout completion, complete
packet counts, zero kernel drops, valid checksums and matching capture
timestamps, interface, MACs, addresses, router IDs and area support absence.
Truncation, forced termination and missing positive traffic refuse proof.
Retained packet/configuration/binary hashes and native FRR answers attribute
this current session; they do not replace missing historical originals or
establish kernel, VM or conformance results.
<!-- source: internal/le/interoplab/bgp/prepare_nssa_capture.go -- prepareNSSAPeers -->
<!-- source: internal/le/interoplab/bgp/prepare_registry.go -- registerPeerPreparation, prepareRegisteredPeers -->
<!-- source: internal/le/interoplab/bgp/check_nssa_wire.go -- adoptNSSAFirstEpochCapture, observeNSSAFirstEpoch -->
<!-- source: internal/le/interoplab/bgp/check_packet_capture.go -- packetCapture -->

`ospf-virtual-link-frr` and `ospfv3-vlink-frr` put a transit FRR between Ze and
the far virtual-link endpoint. VLAN 100 connects Ze `eth1` to transit `eth1`;
VLAN 200 connects transit `eth2` to the far endpoint's `eth2`. Docker `eth0`
remains the management link and carries no OSPF adjacency. The routed data
links use `10.200.0.0/30` and `10.200.0.4/30`, with IPv6
`2001:db8:100::/64` and `2001:db8:200::/64`.
The OSPFv2 endpoint is FRR. OSPFv3 uses the existing BIRD peer image because
FRR 10.3.1 did not implement the OSPFv3 virtual-link configuration command
(not re-observed at 10.7.1, the release the lab runs).
Ze advertises `192.0.2.1/32` and `2001:db8:10::1/128` from the dedicated
passive interface `backbone0`, so the IPv4 host prefix is the interface's primary
address rather than an unadvertised secondary beside `127.0.0.1` on `lo`.

The checker requires the far endpoint's address in Ze's Full backbone neighbor
record and an OSPF route at the independent endpoint for Ze's backbone host prefix. The OSPFv3 record
comes from `show ospf ipv6 neighbor | limit address-family ipv6-unicast | recursive`, the instance the virtual
link runs in, since an OSPFv3 view without the keyword answers every running address family. Changing the transit egress
cost from 10 to 30 must change the virtual cost from 20 to 40 without changing
the database-exchange identity or persistent adjacency-reset counters. Taking
that data interface down must withdraw the route and virtual reachability;
bringing it up must restore both through a new database exchange.

Ze's existing RIB and kernel FIB plugins install the transit route. The checker
reads the actual kernel route to the far data subnet, requires the intermediate
router as next hop on `eth1`, and requires withdrawal and restoration across the
same down/up cycle. IPv6 uses the transit router's observed link-local address.
Neither endpoint receives a preinstalled transit or backbone route; FRR uses
its normal zebra forwarding and BIRD exports OSPF routes through its kernel protocol.

`ospf-virtual-link-frr` ends with assertion 12. The checker injects a Type-10 opaque LSA
into Ze's backbone (`debug ip ospf inject opaque`) and waits for it under area `0.0.0.0` of
the far endpoint's `show ip ospf database opaque-area json`. The virtual link is Ze's only
backbone adjacency and is already Full, so only a flood over it carries the LSA (RFC 5250
Section 3.1). Both endpoints set the O-bit (`opaque true`, `capability opaque`), because
FRR 10.7.1's `ospf_ls_upd_list_lsa` drops an opaque LSA from a neighbor that did not.
Assertion 12 has not run yet.
<!-- source: internal/le/interoplab/bgp/prepare_virtual_link.go -- prepareVirtualLinkPeers -->
<!-- source: internal/le/interoplab/bgp/check_virtual_link.go -- checkOSPFVirtualLink, requireOpaqueOverVirtualLink -->
<!-- source: test/interop/scenarios/ospf-virtual-link-frr/ -- OSPFv2 configurations -->
<!-- source: test/interop/scenarios/ospfv3-vlink-frr/ -- OSPFv3 configurations -->

`ospfv3-lan-dr-others-frr` puts four OSPFv3 routers on the lab bridge: Ze, and FRR as
`frr`, `frr-sink` (host 15) and `frr-other` (`frr-other.conf`, host 14). `frr` and
`frr-sink` have the priorities 100 and 50 and take the Designated Router and Backup
roles. Ze and `frr-other` have priority 0, so they stay 2-Way. The checker first reads
that state in `frr-other`'s `show ipv6 ospf6 neighbor`, then requires Ze's kernel to
route `2001:db8:77::1`, which only `frr-other`'s loopback holds, through the link-local
address of `frr-other` on `eth0` (RFC 5340 Section 4.8.2), then reads the state again.
A Ze that takes a next hop from a Full adjacency alone fails assertion 2 with no kernel
route.
<!-- source: internal/le/interoplab/bgp/register_ospfv3_lan_dr_others.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_ospfv3_lan_dr_others.go -- checkOSPFv3LANDROthers -->

`ospfv3-lan-ze-dr-frr` makes Ze the Designated Router of the lab bridge, with two FRR
routers of priority 0, `frr` and `frr-sink`. Those two have no adjacency with each other,
so a new Link-LSA of `frr` reaches `frr-sink` only when Ze floods it back out of the
interface it came in on (RFC 5340 Section 4.5.2, RFC 2328 Section 13.3). The checker reads
on `frr-sink` that Ze leads and that `frr` is 2-Way, then that `frr`'s Link-LSA lacks
`2001:db8:88::/64`. It adds `2001:db8:88::3/64` to `frr`'s `eth0`, and the prefix must
appear in that Link-LSA on `frr-sink`. Last it reads the neighbor states again. FRR
originates the new Link-LSA because `ospf6_zebra_if_address_update_add` calls
`ospf6_interface_connected_route_update`. A Ze that keeps a received link-scope LSA to
itself fails assertion 3. Not yet run.
<!-- source: internal/le/interoplab/bgp/register_ospfv3_lan_ze_dr.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_ospfv3_lan_ze_dr.go -- checkOSPFv3LANZeDR -->

`ospf-self-lsa-flush-frr` proves RFC 2328 Section 13.4 for an LSA Ze no
longer wishes to originate. Two reloads leave FRR holding Ze's default
AS-external-LSA at sequence 0x80000003 or later. FRR's `eth0` then goes down,
Ze is stopped and started (`opStop`, then `opStart`), so it originates the
default again at 0x80000001, and `ze-reload-withdraw.conf` withdraws it. No
neighbour is left to acknowledge the flush, so Ze's own copy must leave its
database (RFC 2328 Section 14), and the checker waits for that in
`show ospf database | limit type external` before FRR comes back. In the
database exchange that follows, FRR hands Ze the instance from before the
restart. Ze must flush it at MaxAge with FRR's own
sequence number, so the LSA must leave FRR's database and the default must
leave `show ip route ospf json`, whose answer is `{}` once FRR's OSPF table is
empty. The text form prints nothing then, and the lab never reads an empty
answer as an absence. A Ze that keeps its flushed copy fails assertion 18. A Ze
that ignores the returned instance leaves both in FRR and fails assertion 21.
The branch of `(*LSDB).handleSelfReceived` for a copy still held at MaxAge is
proven by `TestRFC2328SelfOriginatedNoLongerWantedIsFlushed` alone. `opStop` returns only once
Docker reports the container stopped, so the start that follows cannot race a
container that is still shutting down. The scenario has not run since step 4
waits for the copy to leave.
<!-- source: internal/le/interoplab/bgp/check_ospf_self_flush.go -- ospfSelfLSAFlushOperations, ospfSelfFlushFRRRoutes, ospfSelfFlushZeExternals -->
<!-- source: internal/le/interoplab/bgp/check_engine.go -- opStop -->

`ospf-gr-frr` and `ospf-gr-helper-broadcast-frr` prepare FRR 10.7.1 with
`graceful-restart prepare ip ospf`, save ospfd's PID, and send that process
SIGTERM. Preparation alone does not restart the daemon. Watchfrr owns the
restart; the checker neither starts a competing ospfd nor stops zebra, the
container, or its network. The existing post-restart Full wait also requires
a different ospfd PID. The broadcast helper still requires no prior helper
exit, then `reason="flushed"` within 100 seconds, shorter than the 120-second
grace period, and Full on both sides.
The helper fixture enables Prometheus so those assertions read the daemon's
actual counters; Netdata collectors are disabled because they are not involved.
Without the registry, `show metrics values` refuses instead of proving that
no earlier helper exit occurred.
<!-- source: test/interop/scenarios/ospf-gr-helper-broadcast-frr/ze.conf -->
FRR's [`ospf_gr_prepare` and `ospf_gr_restart_exit`](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospf_gr.c)
originate and flush the Grace-LSA;
[`ospf_finish_final`](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospfd.c)
preserves LSAs and routes during prepared shutdown, and
[`daemon_down`, `wakeup_down`, and `try_restart`](https://github.com/FRRouting/frr/blob/frr-10.7.1/watchfrr/watchfrr.c)
drive the supervised restart.
<!-- source: internal/le/interoplab/bgp/check_extras.go -- scenarioExtras, ospfGRSignalPrepared, ospfGRReplacementNeighbor -->

`ospf-sr-frr` reads the kernel label table with the installed
iproute2 command `ip -f mpls route show 16100`, not the absent `mpls -ls`
utility. The destination filter selects label 16100; the existing content
assertion still requires that label, so an empty successful query fails.
FRR's Prefix-SID prefix 10.255.255.3/32 sits on FRR's
loopback: FRR's `sr_prefix_sid` looks the prefix up on an interface and, when
none holds it, defers the Prefix-SID without an error, so no label 16100 would
reach Ze.
<!-- source: internal/le/interoplab/bgp/check_extras.go -- scenarioExtras -->
<!-- source: test/interop/scenarios/ospf-sr-frr/frr.conf -- interface lo, segment-routing prefix -->

The scenario also sends labelled traffic to Ze. Ze's `no-php` Prefix-SID for its loopback
10.255.255.2/32 has index 201, so FRR keeps label 16201: `sr_prefix_out_label` answers
Ze's SRGB plus the index when the NP-Flag is set and the E-Flag is clear. The checker
reads `16201 dev lo` in Ze's kernel and `label 16201` on FRR's route, pings the loopback
from FRR, and reads the labelled echo request in Ze's capture. The preparation is the one
`ospfv3-sr-labels-freertr` uses. `ze-sysctls` turns reverse-path filtering off, because
the popped packet re-enters through `lo` and a strict filter refuses its source there.
<!-- source: internal/le/interoplab/bgp/prepare_sr_own_sid.go -- prepareOSPFSR -->

`ospfv3-sr-labels-freertr` runs the same exchange for OSPFv3 (RFC 8666) against
freeRouter; "OSPFv3 Segment Routing against freeRouter" describes it.

`ospf-sr-anycast-nexthop-frr` proves RFC 8665 Section 5's rule that a router
"MUST take into account ... the E-, NP-, and M-Flags advertised by the next-hop
router if that router advertised the SID for the prefix", for a next hop that is
not the binding's Originator. Ze and two FRRs share one broadcast LAN with SR on.
Each peer enables `segment-routing on` inside `router ospf`, before configuring
its SRGB and Prefix-SID. FRR 10.7.1 registers the enable command only in that
context; placing it at top level leaves SR disabled even when adjacency forms.
Both FRRs bind index 100 to the anycast `10.255.255.100/32` on `lo` with PHP
requested: `frr` (router-id 192.0.2.3) at stub cost 1, so it is Ze's only next
hop, and `frr-sink` (192.0.2.1) at cost 50. Ze reads Extended Prefix LSAs in
LSDB key order, and both FRRs use the same Opaque ID, so 192.0.2.1 becomes the
Originator and the next hop is the second advertiser. The checker first requires
that order from Ze's `show ospf database | limit type opaque-area` (a lab where the next hop
became the Originator passes either way, so it fails instead). It then reads
`ip -f mpls route show` in Ze's container until in-label 16100 is popped toward
the next hop, holds that pop for 15 seconds (three times OSPF's 5-second SPF
hold ceiling), failing on the first read that is not the pop, and re-reads the
LSDB order at the end. A single read cannot discriminate: the first pop can be
the route Ze installed before the second advertiser's LSA reached its SR table,
when the next hop was the binding's only advertiser, and a Ze applying only the
Originator's flags pops then too. Such a Ze later swaps 16100 to 17100, the next
hop's SRGB base plus the index. Results on 2026-11-14 (arm64, QEMU docker-lab
guest, FRR 10.7.1): with the body of `(*srInstaller).forwarding` restored to its
form before 19de202493, FAIL at assertion 3, "the pop held for 5.046s, then
sample 5 found in-label 16100 is swapped, not popped: 16100 as to 17100"; the
real build passes (1m49s).
<!-- source: internal/le/interoplab/bgp/check_ospf_sr_anycast.go -- checkOSPFSRAnycastNextHop, ospfSRAnycastOriginatorVerdict, ospfSRAnycastPopVerdict, assertOSPFSRAnycastPop, holdOSPFSRAnycastPop -->
<!-- source: test/interop/scenarios/ospf-sr-anycast-nexthop-frr/ -- configurations -->

`ospf-ext-prefix-link-frr` is the Extended Prefix/Link scenario: it proves both
directions of the RFC 7684 exchange. FRR enables `capability opaque` and
`segment-routing on` inside `router ospf` and holds its Prefix-SID prefix on a
loopback, so it originates Extended Prefix and Extended Link LSAs. Without the
loopback FRR defers the Prefix-SID and originates no Extended Prefix LSA. Ze
originates both types too, so a substring match on Ze's `show ospf database
opaque-area` passes on Ze's own LSAs alone. The checker decodes that answer and
binds each decoded row to its `advertising-router`: it requires an Extended
Prefix row and an Extended Link row from FRR's router-id, and one of each from
Ze's. On FRR's side it reads `show ip ospf database opaque-area json` and
requires, under `areaLocalOpaqueLsa.areas`, an LSA whose Link State ID has
opaque type 7 and one with opaque type 8, each with `advertisingRouter` equal
to Ze's router id. A match on Ze's address alone is not enough, because FRR's
own Extended Link LSA names Ze as its Link ID. The Ze read waits rather than
reading once at Full, because FRR schedules each opaque type `min_ls_interval`
after the previous once an opaque-capable neighbor appears
(`ospf_opaque_lsa_originate_schedule`). Results on 2026-11-14 (arm64, QEMU
docker-lab guest, FRR 10.7.1): with FRR's Prefix-SID on no loopback, FAIL at
assertion 2, "no decoded Extended Prefix LSA advertised by 172.30.0.3"; with
the fixture corrected, pass (1m13s).
<!-- source: internal/le/interoplab/bgp/check_ospf_ext_prefix_link.go -- checkOSPFExtPrefixLink, waitOSPFExtFromFRR, ospfExtPrefixLinkVerdict, waitOSPFExtAtFRR, frrOSPFExtFromZeVerdict -->
<!-- source: test/interop/scenarios/ospf-ext-prefix-link-frr/ -- configurations -->

`bgp-graceful-restart-frr` retains its original session, route, GR and EOR
checks and adds two strict input speakers with FRR as the independent receiver.
One source omits IPv4 from GR while advertising a 40-second IPv4 LLST; its
IPv6 family has a 20-second GR period followed by the same LLST. The other
source advertises zero LLST. After fencing initial receipt and bilateral FRR
LLGR negotiation, the checker sends each native source `USR1` through
`Lab.Signal`. Only this oracle handles that signal: 15 seconds later it closes its
BGP socket without NOTIFICATION, stops KEEPALIVEs, and keeps PID 1, the container
and its next-hop interfaces alive until its existing bounded lifetime ends or lab
cleanup. Unexpected peer closure, NOTIFICATION, or lifetime expiry before control
remains a failure.

Ze starts its timers when it sees the source go DOWN, so the checker measures
that moment in Ze's own state. It runs from the last query that still read
Established to the first answer that did not, and an interval wider than the
three-second observation margin refuses the run. The 15 seconds give the checker
an Established reading after its order returned: `docker kill` took more than three
seconds on a loaded server, and that time is not Ze's.
<!-- source: internal/le/interoplab/bgp/check_llgr.go -- llgrLoseSource -->
<!-- source: internal/le/interoplab/bgp/speaker_llgr.go -- llgrLossDelay, runLLGRSourceConnection -->

The checker requires immediate
removal for zero LLST, immediate IPv4 LLGR_STALE, and IPv6's conventional-to-LLGR
transition.
IPv4 must expire at its original DOWN+40 deadline while IPv6 survives until
DOWN+60. FRR's established/dropped connection counters must remain unchanged;
its recomputed wall-clock epoch is not a session identity. Complete observation
cycles, including final expiry probes, must stay within the sampling bound.
Each cycle also asks FRR once for a route that no source loss touches. One answer
without it, or with its path as `removed`, fails the run. A path that FRR shows as
`removed` counts as absent, so it is refused before the expiry and accepted at it.
<!-- source: internal/le/interoplab/bgp/check_llgr.go -- llgrObserveExpiry, llgrRequireBaseline, llgrRouteState, llgrCheckWindow -->
An explicit FRR-origin received-route check preserves the original reverse
direction proof despite the added native sources. This does not cover
reconnect F-bit or received-stale-policy behavior.

In the last phase FRR runs `clear bgp <ze>`, which sends Cease/Administrative Reset, and
then shuts the neighbor down so that it does not come back. RFC 4724 Section 4 retains
nothing after a NOTIFICATION. Within 20 seconds Ze must hold no route of FRR and no
`gr-state` for it, and an observer at .15 (`speaker3-args`) must read the withdrawal of
10.20.0.0/24. The checker first requires that FRR announced a Restart Time of at least 80
seconds, so the end of a retention cannot pass for this. The whole scenario passed on
2026-12-30 on Linux. With a Ze that retains routes after a NOTIFICATION, this phase failed the
same day at its step 4: Ze still held the route of FRR.
<!-- source: internal/le/interoplab/bgp/check_gr_notification_frr.go -- checkGRNotificationFRR, requireGRNotificationReceived, requireGRNotificationObserver -->
<!-- test: internal/le/interoplab/bgp/check_gr_helper_timers_test.go TestGRNotificationPredicates -->

The receipt query is `show rib bgp | received | json`; its CLI output is the
piped row document of "Querying Ze": the route rows under `routes` beside a
`pipe` chain that holds `{"op":"received"}`. An empty `routes` array is a measured RIB with
no matching route; null, a bare array and an object with no `received` step
in its chain are not valid CLI observations.

The received-route fence retains the last completed CLI result (stdout, stderr,
exit status and parse error), the last successfully measured RIB, and probe
counts when it fails. A final cancelled Docker exec cannot overwrite this
earlier evidence. Capturing it adds no queries or time to the original
30-second receipt fence and changes none of the 40/60-second expiry windows.
FRR route-observation errors retain the queried prefix and raw JSON response,
so an invalid route can be distinguished from an unexpected response shape.
<!-- source: internal/le/interoplab/bgp/check_llgr.go -- llgrReceivedFence -->

`bgp-llgr-stale-received-frr` covers a route that a neighbor sends with
LLGR_STALE (RFC 9494 Sections 4.3 and 4.6). No timer runs in it: the source
session stays up, and FRR's outbound route-map puts the community on
198.51.100.0/24.

| Peer | Session with Ze | Announces |
|------|-----------------|-----------|
| `frr` | external, LLGR in both directions | 198.51.100.0/24 with LLGR_STALE, 203.0.113.0/24 with community 65001:100 |
| `frr-backup` | external, no GR, no LLGR | 198.51.100.0/24 with a longer AS_PATH |
| `frr-sink` | internal, no GR, no LLGR, `community { send none; }` | nothing |

`frr-backup` and `frr-sink` hold `graceful-restart-disable`, so the checker first
reads FRR's own neighbor JSON. The GR and the LLGR entry must be absent, beside
the IPv4 multiprotocol entry that shows the capabilities were listed. A run that
fails there reports `unproven`.

An absence is read only after a fence. `frr-backup` drops the prefix from its own
table at once, before Ze has acted, so a table without it proves nothing by
itself. The checker waits until Ze has selected the stale path, runs
`request quiesce`, and only then makes `frr` announce 192.0.2.0/24. A table that
holds this fence is later than every UPDATE Ze sent for the prefix. After the
reload the withdrawal of the fence does the same work.
<!-- source: internal/le/interoplab/bgp/check_llgr_stale_received.go -- checkLLGRStaleReceivedFRR, llgrStaleRun -->
<!-- source: internal/le/interoplab/bgp/check_llgr_stale_received_predicate.go -- requireFRRWithoutGracefulRestart, requireLLGRStaleRoute, requireLLGRStaleSources, requireLLGRStaleWinner -->
<!-- source: internal/le/interoplab/bgp/register_llgr.go -- init -->

`bgp-nexthop-self-local-auto-frr` retains both original self-next-hop checks
and adds AIGP on the general forwarding path. The received metric is 100;
source-link cost 7 and destination-link cost 43 must produce 107 and Ze's
next hop at FRR. GoBGP is the unchanged-next-hop control and must retain 100.
The fixture's ASes are in one administrative domain. FRR 10.3.1 requires both
`neighbor ... aigp` and `neighbor ... oad` to retain received AIGP on eBGP;
`aigp` alone leaves the route installed but discards its AIGP attribute.
`oad` keeps the session eBGP, including its AS-path and next-hop assertions.
See the pinned [FRR receive gate](https://github.com/FRRouting/frr/blob/frr-10.3.1/bgpd/bgp_attr.c#L3421-L3427).
<!-- source: test/interop/scenarios/bgp-nexthop-self-local-auto-frr/frr.conf -- AIGP-enabled OAD neighbor -->
A third-party next hop initially has no distance: the rewritten route must
be absent while the unchanged control holds it. An SDK route installation
with metric 11 restores 111, then metric 7 produces 107; replacing that
distance with zero withdraws the whole rewritten route, and restoring 7
recovers it again. Source UPDATE, EOR and session counters fence the recovery
against a new advertisement.
FRR's established/dropped counters and local/foreign socket ports are also
captured before the initial withheld inventory and checked after every metric
transition and the final baseline checks. Recovery through a replacement
recipient session cannot satisfy that fence.

A separate iBGP wire recipient uses the existing `speaker-args` container.
Its passive Ze peer binds the explicit lab address; `local ip auto` supplies
no address for a passive listener. The original FRR local-auto checks remain
unchanged. The wire recipient records one connection's original received frames,
never reconnects, and
must observe exact AIGP TLVs 107 and 111, Ze's next-hop bytes, and a complete
withdrawal of `10.10.3.0/24`. Its history also checks the subsequent
107/withdrawal/107 transitions. Both the FRR readiness prefix and a checker
release route precede injection; the release follows all recipients' initial
EORs. This carries the former `aigp-source-cost-recovery` draft's wire contract
on a legal source topology: 127/8 NEXT_HOPs are rejected before AIGP, even when
unassigned to a host interface. Run it with
`INTEROP_SCENARIO=bgp-nexthop-self-local-auto-frr ./le test integration interop`.
<!-- source: internal/le/interoplab/bgp/speaker_aigp.go -- runAIGPWireRecipient -->
<!-- source: internal/le/interoplab/bgp/check_aigp_wire.go -- releaseSynchronizedAIGPSource, requireAIGPWire -->
<!-- source: test/interop/scenarios/bgp-nexthop-self-local-auto-frr/ -- source, wire and foreign recipients -->

`bgp-labeled-withdraw-compatibility-frr` also exercises VPNv4 and VPNv6,
with each prefix announced under three distinct RDs. Compatibility values
`800000` and `123456` withdraw two RDs while the third survives. FRR's
RD-keyed table and exact withdrawal log identify each route. After the
injector goes down, only the surviving RD may receive another withdrawal;
the previously removed routes must not be withdrawn twice. Receiver session
generation and a subsequent received KEEPALIVE fence the final observation.

`bgp-vpn-withheld-withdraw-frr` covers the sending half of RFC 8277 Section
2.4 on the forward rail. The injector announces two VPNv4 routes at one RD and
two labelled-unicast routes, each under one label, then re-announces one of
each under three labels with NO_EXPORT, which ze withholds from FRR (an
external peer) and converts into withdrawals. FRR must lose exactly those two
routes, keep both siblings, decode one withdrawal of each, and keep its
session generation, having decoded only the one-label VPN announcement. A
VPN withdrawal that copied the three-label stack would leave FRR a 72-bit
IPv4 prefix and be refused. The labelled-unicast leg does not discriminate:
FRR walks a copied stack to its bottom-of-stack bit.
<!-- source: internal/le/interoplab/bgp/check_vpn_withheld_withdraw.go -- checkVPNWithheldWithdraw -->
<!-- source: test/interop/scenarios/bgp-vpn-withheld-withdraw-frr/ -- one-label announcement, withheld three-label revision -->

`bgp-flowspec-sctp-gobgp` supplies both a covering unicast route and a FlowSpec
from GoBGP, checks the installed kernel rule, then withdraws and restores only
the unicast route. Its checker requires the existing FlowSpec filter to
disappear and return without another FlowSpec announcement. Finally it
withdraws the FlowSpec itself. Empty-ruleset checks require nft's JSON response,
not a table that should have been removed.

`bgp-flowspec-gobgp` retains its originated-rule and OR-of-AND checks and adds
a received rule with a nonzero next hop. A byte-preserving relay captures
the UPDATE delivered to GoBGP: its MP_REACH next-hop length must be zero,
and GoBGP must decode the rule and traffic-rate action. Withdrawing and
restoring only the covering route drives stored replay without a new source
FlowSpec UPDATE. The checker requires the same rule and action after recovery.
This independent-peer scenario covers IPv4 FlowSpec; the four-family wire
matrix remains a separate internal proof.

The Linux `integration`-tagged
`TestSelectedFlowSpecKernelPacketSemantics` uses an isolated network namespace
and actual UDP packets to distinguish ordered terminal and continuing actions,
deferred DSCP marking, withdrawal, and excess-rate drops. It requires
`CAP_SYS_ADMIN`, `CAP_NET_ADMIN`, and nftables kernel support. A capability skip
is not packet-forwarding evidence.

<!-- source: internal/le/interoplab/bgp/checkers.go -- bgp-flowspec-sctp-gobgp -->
<!-- source: internal/plugins/flowspec-firewall/rfc8955_selected_integration_linux_test.go -- TestSelectedFlowSpecKernelPacketSemantics -->

| # | Scenario | Daemons | What It Tests |
|---|----------|---------|---------------|
| 01 | bgp-ebgp-ipv4-frr | Ze, FRR | Basic eBGP session establishment |
| 02 | bgp-ebgp-ipv4-bird | Ze, BIRD | Basic eBGP session with BIRD |
| 03 | bgp-ibgp-frr | Ze, FRR | iBGP session (same AS) |
| 04 | bgp-4byte-asn-frr | Ze, FRR | 4-byte ASN negotiation (RFC 6793) |
| 05 | bgp-routes-from-frr | Ze, FRR | Ze receives routes originated by FRR |
| 06 | bgp-routes-from-bird | Ze, BIRD | Ze receives routes originated by BIRD |
| 07 | bgp-routes-to-frr | Ze, FRR | FRR receives routes originated by Ze |
| 08 | bgp-triangle | Ze, FRR, BIRD | Three-way topology, multi-peer stability |
| 09 | bgp-route-withdrawal-frr | Ze, FRR | Route withdrawal propagation |
| 10 | bgp-ipv6-ebgp-frr | Ze, FRR | IPv6 eBGP session and route exchange |
| 11 | bgp-addpath-frr | Ze, FRR | ADD-PATH capability (RFC 7911) |
| 12 | bgp-route-refresh-frr | Ze, FRR | Ordinary local origin reissue and negotiated IPv4 unicast refresh (RFC 2918 and RFC 7313). FRR holds three prefixes before the authenticated producer repeats the first. The ordinary deciding RIB must settle that target at a newer origin generation for the same peer. FRR then issues an inbound soft clear. The capture on Ze’s eth0 must show one established TCP session, both OPENs advertising refresh and enhanced refresh, the initial IPv4 End-of-RIB, exactly one target before the FRR request, and exactly one replay between Ze’s BoRR and EoRR. Any target withdrawal fails. The checker joins tcpdump, checks packet and drop counts, and reads all three routes and session state from FRR again. |
| 13 | bgp-graceful-restart-frr | Ze, FRR, three raw speakers | Graceful Restart negotiation (RFC 4724), the LLGR timers of two sources, and a hard `clear bgp` of FRR, after which Ze retains nothing (`spec-bgp-graceful-restart-rfc-defects` AC-8 (a)). Verified 2026-12-30 on Linux: PASS (7m19s), the phase with the hard clear included. That phase is red at its step 4 when Ze retains routes after a NOTIFICATION |
| 14 | bgp-route-server-frr | Ze, FRR, BIRD | Route server: forwards without inserting own ASN |
| 15 | bgp-community-frr | Ze, FRR | Standard community propagation |
| 16 | bgp-extended-community-frr | Ze, FRR | Extended community propagation |
| 17 | bgp-md5-auth-frr | Ze, FRR | TCP MD5 authentication (RFC 2385) |
| 18 | bgp-ebgp-gobgp | Ze, GoBGP | eBGP session with GoBGP |
| 19 | bgp-routes-gobgp | Ze, GoBGP | Route exchange with GoBGP |
| 20 | bgp-role-frr | Ze, FRR | RFC 9234 Role capability negotiation |
| 21 | bgp-role-gobgp | Ze, GoBGP | RFC 9234 Role capability negotiation |
| 22 | bgp-evpn-frr | Ze, FRR | EVPN Type-2 route exchange; FRR accepts an IP Prefix route (Type 5) whose Overlay Index is the ESI. FRR 10.3.1 printed no Type 5 ESI in any view (not re-observed at 10.7.1), so bgp-evpn-gobgp asserts its octets |
| 23 | bgp-vpn-frr | Ze, FRR, BIRD | VPN-IPv4 route exchange with FRR; RFC 4659 Section 3.2.1.1 VPN-IPv6 next hops, read at BIRD (the 48-octet field's link-local, which FRR 10.3.1 did not display; not re-observed at 10.7.1) and at FRR (the off-link route's sole global) |
| 24 | bgp-flowspec-frr | Ze, FRR | FlowSpec rule exchange |
| 25 | bgp-ipv6-ebgp-bird | Ze, BIRD | IPv6 eBGP route exchange |
| 26 | bgp-ipv6-ebgp-gobgp | Ze, GoBGP | IPv6 eBGP route exchange |
| 27 | bgp-multihop-ebgp-frr | Ze, FRR | Multi-hop eBGP with outgoing-ttl |
| 28 | bgp-evpn-gobgp | Ze, GoBGP | EVPN Type-2 route exchange, Ethernet A-D ESI Labels, and the IP Prefix route (Type 5) sent with overlay-index esi: GoBGP reads the non-zero ESI and a zero GW IP from the NLRI (RFC 9136 Section 3.1) |
| 29 | bgp-vpn-gobgp | Ze, GoBGP | VPN (L3VPN) route exchange |
| 30 | bgp-flowspec-gobgp | Ze, GoBGP | FlowSpec rule exchange |
| 31 | bgp-multihop-ebgp-bird | Ze, BIRD | Multi-hop eBGP with outgoing-ttl |
| 32 | bgp-multihop-ebgp-gobgp | Ze, GoBGP | Multi-hop eBGP with outgoing-ttl |
| 33 | bfd-frr | Ze, FRR | BFD opt-in and BFD-triggered BGP teardown |
| 34 | bgp-ecmp-frr | Ze (bgp-rib, rib, fib-kernel, connected, interface), FRR 10.7.1, FRR-sink 10.7.1, GoBGP 4.11.0 | Symmetric eBGP ECMP FIB parity and member withdrawal (`spec-fib-depth` AC-3, AC-14): both Ze (`.2`, AS 65001, `multipath { maximum-paths 2; relax-as-path true; }`) and FRR (`.3`, AS 65002, `bgp bestpath as-path multipath-relax`, `maximum-paths 2`) peer with `frr-sink` (`.15`, AS 65003) and GoBGP (`.5`, AS 65004). Equal-cost `10.100.0.0/24` must land in both FRR (`show ip route 10.100.0.0/24 json`, active+fib) and Ze's kernel FIB (`ip -4 -j -N route show exact 10.100.0.0/24`, proto 250) with exact nexthop set `{.5, .15}`, and appear in `show rib \| ecmp`. Unequal-cost control `10.100.2.0/24` (`frr-sink` prepends 65003) must install sole nexthop `{.5}` on both. Withdrawing `10.100.0.0/24` on GoBGP must transition both kernel FIBs to sole nexthop `{.15}`. Results, 2026-11-25, Docker lab on amd64 (`7.3.0-ze`): PASS (5m37s, ze image `sha256:d682d3a20001`); discriminated RED when `sysRIB.ecmpGroup` skips `winner.ecmpNextHops` (`sha256:ffaf84805df2`, assertion 8: Ze's equal-cost group read back as `null`) |
| 35 | bgp-srv6-frr | Ze, FRR | Ze receives the IPv6 VPN route FRR exports from its default instance with an SRv6 SID |
| 36 | bgp-remove-private-as-frr | Ze, FRR, GoBGP | remove-private-as export policy to FRR |
| 37 | bgp-remove-private-as-as4path-frr | Ze, FRR, BIRD | remove-private-as handling for AS4_PATH private ASNs |
| 38 | bgp-vpn-addpath-frr | Ze, FRR | ipv4/mpls-vpn over ADD-PATH with no path-information: FRR holds the exact RD, prefix and label, so ze wrote Path Identifier 0 (RFC 7911 Section 3) |
| 39 | ldp-keepalive-expiry-frr | Ze, FRR ldpd | ze's LDP KeepAlive Timer expires after an `ldplab` nft table in ze's container rewrites the TCP window ze advertises on the session to zero, so FRR can send ze no PDU while its kernel still acknowledges ze's segments (a drop of FRR's segments would also drop the ACKs they carry and stall ze's own stream); FRR logs `msg[in]: notification: ... status KeepAlive Timer Expired (fatal error)` (RFC 5036 Section 3.5.1.2.3) and leaves OPERATIONAL. Red with the send reverted: FRR logs only `connection closed by remote end`. Ships its own `daemons` (`ldpd=yes`) and gives ze transport address 172.30.0.250 so ze is the active LSR |
| 53 | ldp-init-unknown-tlv-frr | Ze, FRR ldpd | RFC 5036 Section 3.3 on ze's receive side: "if U is clear (=0), a notification MUST be returned to the message originator and the entire message MUST be ignored". FRR cannot send an unknown TLV, so an `ldplab` nft rule in ze's container rewrites the type of the first Capability TLV in FRR's real Initialization (0x8506, the Dynamic Capability Announcement ldpd's `send_init` writes at LDP offset 36) to 0x3f00, U and F clear, and counts each match. FRR, the originator, logs `msg[in]: notification: ... status Unknown TLV`, and stays short of OPERATIONAL for 10 s because ze never answers the ignored Initialization with a KeepAlive. With the rule removed the same peers reach OPERATIONAL, the positive control. FRR proves the Notification reached the originator and decodes as Unknown TLV; the rule's counter proves ze was shown the TLV. Red with `skipTLV` returning nil for every TLV: FRR logs no received `status Unknown TLV` Notification. Shares the `daemons` and the 172.30.0.250 transport address of `ldp-keepalive-expiry-frr` |
| 66 | ldp-backoff-clear-frr | Ze, FRR ldpd | A session that reached OPERATIONAL leaves no setup backoff when it ends (RFC 5036 Section 2.5.3, "After such a configuration action, there is no further need to throttle subsequent session establishment attempts"). Once FRR has reported the session OPERATIONAL for 3 s, FRR runs `clear mpls ldp neighbor <ze's transport address>`: ldpd's `nbr_clear_ctl` calls `session_shutdown` with S_SHUTDOWN, so FRR sends a Shutdown Notification and closes the TCP connection while the adjacency stays. FRR holds the passive role and ze dials on each Hello FRR sends (`processDiscoveryPacket`, `startSessionForAdj`), every 1 s by `discovery hello interval 1`. FRR's `show mpls ldp neighbor json` must report ze OPERATIONAL again with an `upTime` no older than the clear (`nbr_to_ctl` restarts it on each entry to OPERATIONAL) within 8 s of the clear: the released backoff lands near 2 s, a recorded one forbids the dial for 15 s. ze's own log, read at info (`system { log { subsystem { ldp info; } } }`), must carry a new fatal Notification and a new session end (the WARN under `code=doctor-ldp-session-ended`), the proof that the clear reached ze, at least one `ldp: session operational`, the proof that info lines are read, and no new `ldp: session setup failed, next attempt delayed`. Red with the operational arm of `startSessionForAdj`'s session-end callback recording a setup failure (one line changed in the working tree for the run, because the ze image builds from the tree; image `sha256:3c4dee38ac2e` between greens `sha256:a218f6cd97d5` and `sha256:c58b3f2734ff`, 2026-11-13): `ze logged "ldp: session setup failed, next attempt delayed" 1 time(s) after FRR cleared a session that had reached OPERATIONAL: its end recorded a setup backoff, which delays the redial by 15 s or more (the probes ended 15.454s after the clear)`. Shares the `daemons` of `ldp-keepalive-expiry-frr`. The lab adds ze's 172.30.0.250 transport address in ze's prestart (`scenarioHostAddresses`), because ze dials from it on FRR's first Hello: added by the checker, the address could arrive after that dial, and each dial that fails to bind costs a backoff step of 15 s or more |
| 40 | bgp-attr-flags-low-nibble-gobgp | Ze, GoBGP, raw injector | RFC 4271 Section 4.3: attribute 241 sent to Ze at flags 0xCF reaches GoBGP at 0xE0 (low nibble cleared, Partial stamped by Section 5), never 0xEF. Results on 2026-11-14 (arm64, QEMU docker-lab guest): with `attrs[pos] &^= attrFlagsUnusedMask` deleted from `normalizeTransmittedUpdate`, FAIL after 2m41s at assertion 3, the route never reaching GoBGP; the real build passes (1m5s) |
| 41 | bgp-large-community-no-repeat-gobgp | Ze, GoBGP, raw injector, native speaker | RFC 8092 Section 3: an export policy adding values the route already carries leaves GoBGP with each Large Community once, and the native speaker's `no-repeated-large-community` oracle finds no value sent twice on the wire. GoBGP alone cannot go red: it removes repeats on receipt, as the same section requires of a receiver (v4.10.0 decodes every value, then `ValidateAttribute` in `pkg/packet/bgp/validate.go` drops each repeat). Its `ze.conf` lists `bgp-filter-community:egress` in the export chain, which Ze requires since a965ee38fb. Results on 2026-11-14 (arm64, QEMU docker-lab guest): with the `AttrLargeCommunity` branch of `normalizeTransmittedUpdate` disabled, FAIL after 3m8s at assertion 6, the oracle reporting "LARGE_COMMUNITY value 0000fde80000000100000001 transmitted twice in one UPDATE" and the same for 65000:2:2, while GoBGP's own view (assertion 4) still passed; the real build passes (1m42s) | <!-- doc-links: ignore (GoBGP v4.10.0 source in github.com/osrg/gobgp, outside this repository) -->
| 42 | bgp-mup-malformed-t1st-withdraw-gobgp | Ze, GoBGP, raw injector | draft-ietf-bess-mup-safi Section 3.1.3.1: a malformed T1ST withdraws the earlier generation at GoBGP, a well-formed sibling stays, the session stays up. Results on 2026-11-14 (arm64, QEMU docker-lab guest): with `recognizerFor` returning `nlritype.Keep` where it returned `Withdraw`, FAIL after 3m4s at assertion 4, the wait for the valid route sharing the UPDATE timing out; the real build passes (2m2s) |
| 43 | bgp-role-rs-client-learned-not-upward-frr | Ze, FRR 10.7.1, raw injector | RFC 9234 Section 3.1: a route learned on a session where Ze is the Route Server never reaches FRR, Ze's Provider; Ze's own control route does. Results on 2026-11-14 (arm64, QEMU docker-lab guest): with `\|\| srcRole == roleRS` removed from `OTCEgressFilter`, FAIL after 1m22s at assertion 4, FRR holding 10.10.0.0/24, which must be absent; the real build passes (48s) |
| 44 | bgp-rfc7999-blackhole-readvertise-frr | Ze, BIRD, FRR 10.7.1 | RFC 7999 Section 3.1: a BLACKHOLE-tagged route from BIRD is never re-advertised to FRR, an eBGP neighbor with no agreement; the untagged control is. Results on 2026-11-14 (arm64, QEMU docker-lab guest): with `blackholeReadvertiseRefused` returning false, FAIL after 2m2s at assertion 5, FRR holding 10.200.0.1/32, which must be absent; the real build passes (1m34s) |
| 45 | bgp-sr-policy-gobgp | Ze, GoBGP | RFC 9830: GoBGP's RIB, read through `gobgp-paths` (`Dockerfile.gobgp`, a gRPC ListPath reader, because no gobgp CLI release names an SR Policy family), holds Ze's configured IPv4 and IPv6 SR Policies with their distinguisher, color and endpoint, Binding SID label 1048575 and Type A segment labels 16 and 1048575, and a third IPv4 policy (color 300) whose SRv6 BSID 2001:db8::b5 rides the type-13 Binding SID sub-TLV at Length 18 (RFC 9830 Section 2.4.2), which GoBGP prints through its type-13 decoder with no B-Flag. Every policy must also carry the configured Route Target as GoBGP types it, `{"type":1,"subtype":2,"value":"172.30.0.5:0"}` (RFC 9830 Section 1, RFC 4360 Section 4). Red with `parseConfigRoute` writing sub-type 3 (Route Origin) into the community it appends: GoBGP still holds every policy and `String()` still prints `[172.30.0.5:0]`. Removing the append is not a red for this assertion, because the config parser then refuses the configured extended community and Ze never starts. Goal validation for origination: in-range labels never reach the 20-bit range check, so no revert turns the label checks red |
| 46 | bgp-sr-policy-malformed-receive-gobgp | Ze, GoBGP, raw injector | RFC 9830 Section 5: after policies A, B and control C reach GoBGP, A beside a 13-octet NLRI and then B without its Tunnel Encapsulation attribute are each treat-as-withdraw, so GoBGP loses A, then B, keeps C, and its session with Ze stays up: Ze's peer detail for GoBGP shows one connection established and none dropped (GoBGP resets a session that carries an SR Policy NLRI whose length is neither 96 nor 192 bits) |
| 72 | bgp-ls-receive-gobgp | Ze (route server), GoBGP v4.11.0, raw injector | RFC 9552 Section 8.2.2: GoBGP sends a `10.20.0.0/24` startup barrier to wake the raw injector. The injector sends valid BGP-LS Node (`10.95.52.1`) and Link (`10.95.52.11->10.95.52.12`) controls. It then sends one combined UPDATE with a malformed Node NLRI (`10.95.52.9`, TLV 256 overrun) and a valid survivor (`10.95.52.3`). A trailing `10.10.0.0/24` IPv4 fence closes the sequence. After GoBGP holds `10.10.0.0/24`, `gobgp-paths 16388 71` holds all three positive controls and omits `10.95.52.9`. Ze's `show bgp peer | limit ip 172.30.0.5` reports `connections-established: 1` and `connections-dropped: 0` so a session reset cannot pass vacuously |
| 47 | bfd-link-local-frr | Ze, FRR bfdd | RFC 5881 Section 3: a BFD-plugin-pinned single-hop session to FRR's IPv6 link-local on `eth0` reaches Up, each side holding the other's discriminator. Acceptance, not discrimination (see "BFD over link-local") |
| 48 | bfd-link-local-two-links-frr | Ze, FRR bfdd | RFC 5881 Section 3: two sessions to ONE link-local address, one each on `eth1` and `eth2`, reach Up on their own link with their own discriminators crossed, while Ze's Your-Discriminator-zero sends are dropped. Discriminates the receive-side zone reconciliation and the send-side link pinning (see "BFD over link-local") |
| 49 | bgp-exabgp-bridge-sr-policy-gobgp | Ze (exabgp bridge), GoBGP | RFC 9830: an ExaBGP API script writes `announce ipv4 sr-policy ... preference 300` with two Type A segment lists and a Route Target; the bridge hands it to `update text`, whose sr-policy section reaches the registered config-route parser, and GoBGP's RIB (through `gobgp-paths`) holds the NLRI (color 300, endpoint 10.0.0.3), the Preference sub-TLV, labels 16001 and 16002, and the Route Target typed as sub-type 2. Red with the sr-policy registration's `NLRISectionCarriesAttributes` set false, which stops the hand-off. The Route Target on this path comes from `update text`'s own attribute block, not from `parseConfigRoute`: red with the `extended-community` case of `update_text.go` writing sub-type 3, and green with the same change made in `parseConfigRoute` |
| 50 | bgp-exabgp-bridge-rtc-gobgp | Ze (exabgp bridge), GoBGP | RFC 4684 Section 4: an ExaBGP API script writes `announce ipv4 rtc origin-as 65001 route-target 65001:100 next-hop ...`; the bridge hands it to `update text ... mp ipv4/rtc add`, and GoBGP's RIB (through `gobgp-paths 1 132`) holds membership `65001:65001:100`. The 0-bit default membership is not sent: GoBGP v3.31.0 panicked on it (nil Route Target in `BgpServer.propagateUpdate`); v4.10.0 handles a nil Route Target (`processRTCMembership`, `pkg/server/server.go`), and the scenario still sends the specific membership only. Red with the bridge's `rtc` row of `bridgeSAFI` removed, which refuses the line | <!-- doc-links: ignore (GoBGP v4.10.0 source in github.com/osrg/gobgp, outside this repository) -->
| 51 | bgp-exabgp-bridge-vpnv4-frr | Ze (exabgp bridge), FRR | RFC 4364: an ExaBGP API script writes ExaBGP 6.0's `announce ipv4 mpls-vpn 10.0.0.0/24 next-hop ... rd 65001:100 label 100`; the bridge hands it to `update text ... mp ipv4/mpls-vpn add`, and FRR holds the route under RD 65001:100 with remote label 100, its session staying up. Red with the bridge's `mpls-vpn` row of `bridgeSAFI` removed, which refuses the line |
| 52 | bgp-flowspec-redirect-check-frr | Ze (route server, bgp-rib), FRR, raw injector | draft-simpson-idr-flowspec-redirect-02 Section 3: the injector (AS 65004) sends a cover for 192.0.2.0/24 originated in AS 65009, then a FlowSpec rule for that prefix with the 0x0800 redirect-to-IP community and next hop 192.0.2.77. The longest match for the next hop is not originated in the peer's AS, so FRR must hold the rule (`show bgp ipv4 flowspec detail json`) with no `FS:redirect` in its `ecomlist`. No lab daemon originates a 0x0800 rule, hence the raw frames; both reach FRR through Ze's peer-up replay. The plain `show bgp ipv4 flowspec json` is FRR's generic route printer and carries no extended communities, so a check on it passes either way. Red with the RIB's refusal disabled (`flowSpecRedirectRefused` answering false, by Go overlay): FRR holds `"ecomlist":"FS:redirect IP 0x0"` |
| 54 | bgp-route-server-replacement-frr | Ze (route server, bgp-rib), FRR, GoBGP, BIRD | RFC 4271 Section 9.2 and RFC 7947 at a client that negotiated no ADD-PATH: BIRD holds one route for 10.98.0.0/24, and Ze decides whose. The checker first asserts from BIRD's `show protocols all ze_peer` that no ADD-PATH capability was exchanged. GoBGP announces the prefix with one prepended AS, and BIRD holds AS_PATH `65004 65004`. FRR announces it, better and later, and BIRD moves to `65002`. GoBGP re-announces it, still worse, with community 65004:2; Ze's `show rib bgp \| received \| community 65004:2` must list the prefix, the proof the revision reached the route server, and BIRD must keep `65002` through a 20 s window read every second (assertion 12). FRR withdraws it with `no network`; BIRD must reach `65004 65004` with no reading in between that lacks the prefix (assertion 14), then keep it through the window. The two sources are attached receive-only: in a run where Ze also relayed to them, FRR re-advertised GoBGP's route back as `65002 65004 65004` (a route server adds no AS, so nothing stops the loop), and FRR's `no network` became an implicit replacement that never exercised the withdrawal half. Red on 2026-10-26, each from a `git archive` export of HEAD with the Ze image rebuilt: `oweAnnouncement` answering false fails assertion 12 at reading 1, BIRD holding `65004 65004`; `owesWithdrawal` answering false fails assertion 14 at reading 1, BIRD answering the prefix lookup with no route |
| 55 | bgp-route-server-control-community-frr | Ze (route server), FRR, BIRD | RFC 7947 Section 2.2.2.1 and the route server's large control communities: FRR (AS 65002) announces 10.99.0.0/24 with `65001:101:65003`, asking Ze (AS 65001) to prepend once toward BIRD (AS 65003), and 10.98.0.0/24 with `65001:101:65099`, naming a client that is not BIRD; both carry FRR's own `65002:1:1`. BIRD must decode `65001 65002` for the first and `65002` for the second, and its `bgp_large_community` must hold `(65002, 1, 1)` and no value under 65001. Red on 2026-10-27, working tree with the Ze image rebuilt by the harness: `RSPrepend` returning its input fails assertion 5, BIRD decoding `65002` for 10.99.0.0/24; `StripLargeControlCommunities` returning nil fails assertion 6, BIRD holding `(65001, 101, 65003) (65002, 1, 1)` |
| 56 | bgp-paths-limit-receive-bird | Ze, BIRD 3.4.1 | draft-abraitis-idr-addpath-paths-limit Section 3, the receive ceiling against a sender that ignores it: BIRD has no capability 76 and, with `add paths tx`, exports every route its table holds, so four static protocols give 10.70.0.0/24 four paths. Ze advertises `limit { receive 2; }` and must hold exactly two in `show rib bgp \| received`, count two in `ze_bgp_paths_limit_refused_total`, install 10.71.0.0/24 and keep the session. The wait ends once every offered path is held or refused, so the held count is read after the last offer. Red on 2026-10-27, `processValidatedMessage` skipping `receiveCeiling` (a `GOFLAGS=-overlay` build, image rebuilt by the harness): assertion 3, "ze holds 4 paths of 10.70.0.0/24, want the advertised ceiling 2 (refused 0)", which is also the reading that BIRD offered four |
| 57 | bgp-paths-limit-best-path-frr | Ze (route server, bgp-rib), FRR 10.7.1, BIRD 3.4.1 | draft-abraitis-idr-addpath-paths-limit Section 1, best paths under a peer's limit: FRR advertises PATHS-LIMIT 2 for ipv4/unicast, and BIRD (`add paths tx`, `allow bgp_med yes`) gives Ze four paths of 10.72.0.0/24 one at a time, worst first, by enabling static protocols MED 300, 200, 100, then 50. After each step FRR's `show bgp ipv4 unicast 10.72.0.0/24 json` must hold exactly the two best MEDs from Ze; more than two fails at once. Disabling MED 50 must bring MED 200 back under the path identifier FRR held it with before its demotion. Without `allow bgp_med`, BIRD strips a MED on an EBGP export that its own export filter did not set, and every path arrives with none. Red on 2026-10-27, `owePathsLimitElections` returning before it owes an election (a `GOFLAGS=-overlay` build, image rebuilt by the harness): assertion 6, FRR holding MED 300 and MED 200 after MED 100 arrived |
| 58 | bgp-session-protection-frr | Ze (GTSM `ttl { max 1; }`, `control-plane-protection bgp`), FRR 10.7.1 | RFC 5082 Section 2.2 and Section 3, and RFC 7454 Section 4, read at the sender: FRR runs `ttl-security hops 1`, and the checker opens python3 connects to Ze's port 179 inside FRR's container, because FRR's image has no other tool that sets a socket's TTL. A SYN from FRR's address at TTL 254 must time out (only the `ze_gtsm` listen-port term can drop it: FRR is a CoPP neighbor); the same address at TTL 255 must complete the handshake, the control that proves the probe can see a SYN-ACK; a SYN at TTL 255 from 172.30.0.40, an address the checker adds to FRR's interface and Ze does not know, must time out, never reset (only CoPP's `unknown-source-drop` can drop it: GTSM leaves an unknown source alone), and that term's counter in `nft list table inet ze_copp` must rise. FRR's session must keep its established and dropped counts and both ports across the probes. Red on 2026-10-27, each producer broken by a `GOFLAGS=-overlay` build with the image rebuilt by the harness: `peerTerms` without the listen-port term, assertion 4, "a SYN from 172.30.0.3 at TTL 254 got a completed handshake from ze"; `translatePolicy` without `unknown-source-drop`, assertion 6, "a SYN from the unconfigured 172.30.0.40 got a completed handshake from ze" |
| 59 | rtr-stayrtr-preference | Ze (two RTR caches, preference 10 and 20), StayRTR v0.6.4 twice, FRR 10.7.1, BIRD 3.4.1 | RFC 8210 Section 10, cache preference, failover and fail-back observed at BIRD's export: the preferred cache's set is in use first, the standby's after the checker stops the preferred container, the preferred cache's again after it starts it ("RTR cache preference, failover and fail-back" above). Red on 2026-10-27 in phase 1 with the preference sort reversed, and in phase 3 with fail-back disabled. Green in 10 of 10 runs once the StayRTR image carried its Error Report patch and a readiness probe that waits for RTR |
| 60 | bgp-panic-cease | Ze (the ze_le daemon), FRR 10.7.1, BIRD 3.4.1 | RFC 4271 Section 6.7 and Section 4.5, a panic on one session's read path contained to that session: the scenario's `ze-le-daemon` file starts the ze_le build, the checker creates `/run/ze-inject/bgp-read-panic-<FRR address>` in ze's container and makes FRR redistribute 10.49.1.0/24, and the injected panic on that UPDATE must reach FRR as a received NOTIFICATION Cease / Unspecific (`lastResetDueTo` naming a received notification, `lastNotificationReason` a Cease with no named subcode). FRR's session must come back (two establishments, one drop), while ze counts one establishment and no drop toward BIRD and BIRD stays Established. Green on 2026-10-27, twice. Red on 2026-10-27, `ceaseAfterPanic` without its `tryNotificationWithin` send (a `GOFLAGS=-overlay` build, image rebuilt by the harness): assertion 5, FRR's `lastResetDueTo` "Peer closed the session" after ze logged the contained panic. The shipped `ze-linux` holds neither `injectReadPanic` nor the trigger path; only `ze-le-linux` does |
| 61 | isis-import-policy-frr | Ze, FRR 10.7.1 twice (FRR-A, FRR-B on separate links) | `isis filter import` decides what Ze installs and nothing else: the hidden prefix is out of Ze's RIB and FIB, listed by `show rib \| hidden` as hidden by the `isis import` chain, and still flooded on, so FRR-B learns it through Ze ("Separate links between daemons") |
| 62 | ospf-import-policy-bird | Ze, BIRD 3.4.1 | `ospf filter import` sets distance 200 on BIRD's tagged external, which then loses to a static path at 150, while the untagged one keeps 110 and wins, judged per path in `show rib <prefix>` |
| Paired import | isis-import-policy-frr-forked | Ze with external system RIB, FRR 10.7.1 twice | Same source-hidden/control and onward-flooding assertions as the internal scenario, with exact subprocess placement and consumed peer identities. Live paired validation remains required. |
| Paired import | ospf-import-policy-bird-forked | Ze with external system RIB, BIRD 3.4.1 | Same tagged-distance/control assertions as the internal scenario, plus the central-only reject on 10.88.3.0/24 in both placements. Live paired validation remains required. |
| 63 | bgp-rfc8212-default-reject-frr | Ze (route server, bgp-rib), FRR 10.7.1 twice (FRR at host 3 with no Ze policy, the FRR sink at host 15 with an explicit Ze policy) | RFC 8212 Section 3, the EBGP default reject in both directions, against an FRR that keeps its own `bgp ebgp-requires-policy` and holds explicit route-maps toward Ze: with no policy on Ze's FRR session, Ze's `show rib bgp \| best` must hold the sink's 10.81.15.0/24 and not FRR's 10.81.1.0/24 (after FRR's `advertised-routes` names it and Ze counts its UPDATE and End-of-RIB), FRR must hold neither Ze's config-originated 10.81.0.0/24 nor the sink's route, and the sink must receive 10.81.0.0/24 from the same config `update` path. A reload adding a bgp-level `final accept` in both directions must then deliver every route across the FRR session, with FRR and the sink each counting one establishment and no drop. Results on 2026-10-31, each image built by the harness: unmodified (`sha256:16bb31efdbb8`), assertions 1 to 15 pass, so both default rejects hold and the reload's export recovery reaches FRR with no reset, and assertion 16 fails: FRR's 10.81.1.0/24 never reaches Ze's RIB after the reload, because the import policy rising did not yet re-learn the routes the absent policy discarded. Ze's FRR peer now negotiates Route Refresh (`route-refresh enable`), since a rising import on a peer without it is refused (spec D-1). On 2026-10-31, after the import-rise refresh (e9385df360 through 16744a9e7e), the unmodified build passes all assertions in 25s: the reload sends ROUTE-REFRESH to FRR and FRR's 10.81.1.0/24 reaches Ze's RIB with no session reset. `Policy.AcceptsAtEnd` answering `true` for an unconfigured policy (a `GOFLAGS=-overlay` build, `sha256:7a6490c76e9b`): red at assertion 7, Ze's RIB holds 10.81.1.0/24. An export-only break, the `PolicyFilterChain` final verdict skipped for export and `egressFinalAccepts`, `forward_rs.go` and `egress_inject_filter.go` admitting (overlay, `sha256:41f076b8fae9`): red at assertion 8, FRR holds 10.81.0.0/24. The same break without `egressFinalAccepts` left assertion 8 green, so the session write gate is the guard Ze's config-originated route meets |
| 64 | isis-export-policy-frr | Ze, FRR 10.7.1 | `isis filter export` decides what enters Ze's LSP and at what metric: FRR installs the tagged /32 at its link metric plus the 77 the modify set, the untagged /32 at the link metric plus Ze's default 100, and no route for the /24 the prefix-list rejects ("IGP export-policy scenarios"). Results on 2026-10-31 at 697dc6a618, each image built by the harness: unmodified, pass; `exportVerdict` answering accepted at `DefaultRedistMetric`, assertion 2 red with "FRR's IS-IS route for 10.66.0.1/32 has metric 110, want 87"; restored, pass (`sha256:310feaf0c24f`) |
| 65 | ospf-export-policy-frr | Ze, FRR 10.7.1 | `ospf filter export` decides which AS-External-LSAs Ze originates and what they carry: FRR holds the tagged route's LSA at metric 50, E1, tag 200, the untagged one at metric 20, E2, tag 0, and none for the rejected route ("IGP export-policy scenarios"). Results on 2026-10-31 at 697dc6a618, each image built by the harness: unmodified, pass (`sha256:7459d9f4deca`); `applyExportSets` returning its input, assertion 2 red with "FRR's AS-External-LSA for 10.67.1.0/24 has metric 20, want 50" (`sha256:49ebad4b55cc`); restored, pass (`sha256:8cfc88af0ea1`). The first run found FRR 10.7.1 writing "E2 (Larger than any link state path)" for type 2, which the checker now reads by its first word (697dc6a618) |
| 67 | bgp-rapid-reconnect-initial-sync-frr | Ze, FRR 10.7.1 | A session's initial sync ends with its session: FRR runs `clear bgp <ze>` three times, each on the first probe (every 100 ms) that shows the next session Established by its `connectionsEstablished` count, so each clear lands inside ze's initial sync. On the fourth session FRR's `show bgp neighbor <ze> json` must count four establishments and three drops, report `gracefulRestartInfo.endOfRibRecv` for `ipv4Unicast` and `ipv6Unicast` and no other family, and, in that same answer, an `acceptedPrefixCounter` equal to the prefixes ze.conf originates in each family (three IPv4, two IPv6). `show bgp <afi> unicast neighbors <ze> routes json` must then hold each of those prefixes with exactly one path from ze and nothing else, and a last read of the neighbor must still pass. ze advertises Graceful Restart because FRR prints End-of-RIB received only for a peer whose Graceful Restart capability it received (`bgp_show_peer_gr_extra_info`), and FRR clears those flags when a session stops (`bgp_stop`), so the flags read belong to the fourth session. Claimed for the positive outcome only (spec R-9). Results, 2026-11-14, QEMU docker-lab on arm64: pass with ze image `sha256:5f80bd3c10b4`. Revert run with the join of the initial sync removed from the `runOnce` session-end defer through a build overlay, ze image `sha256:484c9683e046`: also pass, so the scenario does not discriminate the fix; the unit test `TestPredecessorSyncWritesNothingOnSuccessor` does |
| 68 | peer-stops-reading-bird | Ze, BIRD 3.4.1 | RFC 4271 Section 8.2.2, Event 10, when the peer has stopped reading and ze still has routes to write to it: the hold timer must drop the TCP connection behind the blocked writer. A frozen BIRD and an idle ze cannot show that, because with nothing to write no writer holds ze's write path and the close succeeds on any build (`bgp-holdtime-deadpeer-frr` is that case). So the checker first requires the session up with two routes held on each side, freezes BIRD's container, and reloads ze with `ze-reload.conf`, which adds 131072 routes to the peer (two /8 split into /24, one UPDATE of 451 octets each, about 56 MiB). The reload delivers them on the running session and is not waited for: it is the writer that blocks. Ze must log `session closed` for BIRD (`Peer.sessionDown`, logged once `Session.Run` has returned) between 5 s and 20.5 s after the freeze. The hold time is 9 s and BIRD's last KEEPALIVE is at most 3 s old at the freeze, so the timer expires 6 s to 9 s after it and the close may take two more; a close that waits for the blocked write instead comes no sooner than the 30 s write budget (`ze.fwd.write.deadline`, which the lab leaves at its default), and 20.5 s is halfway between the two. Two readings then prove the writer was blocked, because without one the timing proves nothing: `/proc/net/tcp` in ze's container showed at least 16 KiB unsent toward BIRD, and ze logged no delivered Hold Timer Expired NOTIFICATION, which it can write only on a free write path. The checker thaws BIRD on every exit path. After the thaw BIRD must log `ze_peer: State changed to up` once more, ze must report the peer Established, BIRD must hold exactly 131074 routes from ze (`show route protocol ze_peer count`), and a last count of both logs must show exactly one session ended and one returned. The scenario's `ze.conf` logs `bgp.peer` at info for the two lines the checker counts |
| 69 | bgp-manual-eor-requested-frr | Ze, FRR 10.7.1 | On a `behavior { manual-eor true; }` peer, Ze sends no End-of-RIB nobody asked for, and sends the one a process asks for from inside the initial sync after the route that process announced first. Session 1: the process announces `10.84.1.0/24` inside its peer-UP handler and asks for nothing; FRR's log must hold the route decode and no `bgp_update_receive_eor` line through a 10 s hold. After `clear bgp <ze>`, session 2: the process announces `10.84.2.0/24` and asks for the IPv4 unicast End-of-RIB inside its peer-UP handler; the log written after the clear must hold the route decode, then exactly one marker through a 10 s hold. FRR's `connectionsEstablished` must read 1, then 2, and the process's records must show each session's requests answered within 4 s. Recorded 2026-11-14 in the Docker lab, each run with the Ze image rebuilt from the tree under test: green on the fix (ze image `sha256:4da4a47314f2...`); red with the requested form suppressed during the sync again in `announceEOR` (assertion 7: FRR never logged the End-of-RIB after the second route; image `sha256:883e8bd4bf3b...`); red with the sync's marker forced on the `manual-eor` peer in `sendInitialRoutes` (assertion 3: FRR decoded 1 End-of-RIB on the first session, where nothing asked for one; image `sha256:fe2dd16c5cfc...`) |
| 70 | bgp-recursive-nh-frr | Ze (bgp-rib, rib, fib-kernel, connected, static), FRR 10.7.1, GoBGP 4.11.0 | Recursive iBGP next-hop resolution and covering-route withdrawal cascade (`spec-fib-depth` AC-2, AC-12): Ze (`.2`), FRR (`.3`, `no ip nht resolve-via-default`), and GoBGP (`.5`) peer in iBGP AS 65001; Ze and FRR hold static `10.250.0.0/24` via on-link `.15`. GoBGP injects `10.200.0.0/24` (`NEXT_HOP 10.250.0.1`), unresolvable control `10.200.1.0/24` (`NEXT_HOP 10.252.0.1`), and direct control `10.200.2.0/24` (`NEXT_HOP .5`). Both FRR and Ze kernel FIBs (proto 250 on Ze) must install `10.200.0.0/24` via `{.15}` and `10.200.2.0/24` via `{.5}`, omit `10.200.1.0/24`, and Ze `show rib nexthop` must resolve `10.250.0.1` to `.15`. Removing `10.250.0.0/24` (SIGHUP `ze-reload.conf` on Ze; `no ip route` on FRR) must withdraw `10.200.0.0/24` from both kernel FIBs while `10.200.2.0/24` and Ze's iBGP session stay up. Results, 2026-11-25, Docker lab on amd64 (`7.3.0-ze`): discriminated RED when `nhResolver.Resolve` stops after one lookup (`sha256:cf06dbced06a`, assertion 5: `10.200.0.0/24` absent from Ze kernel FIB, `network is unreachable`); restored PASS (4m51s, ze image `sha256:23b371c72889`) |
| 71 | bgp-igp-cost-bird | Ze (bgp-rib, rib, fib-kernel, connected, static), FRR 10.7.1, BIRD 3.4.1, GoBGP 4.11.0 | iBGP IGP-cost best-path selection and cost-change reselection (`spec-fib-depth` AC-1, AC-13, RFC 4271 Section 9.1.2.2(e)): all four peers run iBGP AS 65001. FRR (`.3`, lower Router ID and Peer IP) advertises `10.210.0.0/24` with `NEXT_HOP 10.221.0.1` (IGP cost 20); GoBGP (`.5`) advertises `10.210.0.0/24` with `NEXT_HOP 10.222.0.1` (initial IGP cost 10), tying on LOCAL_PREF 100, empty AS_PATH, ORIGIN igp, and MED 0. Phase 1 requires both candidates in Ze's received RIB, Ze `show rib bgp \| limit prefix 10.210.0.0/24 \| best \| reason` selecting `.5` at step `igp-cost`, Ze kernel FIB (proto 250) via `.5`, and BIRD (`show route for 10.210.0.0/24 all`) holding both `peer_a` and `peer_b` with `*`-selected `peer_b` (`via .5`, `bgp_next_hop: 10.222.0.1`). Phase 2 reloads Ze (`ze-reload.conf`, metric 10 -> 30) and flips BIRD (`igp_cost_b_expensive` on, `igp_cost_b_cheap` off), requiring both Ze (reason + kernel FIB proto 250) and BIRD (`*`-selected `peer_a`, `via .3`, `bgp_next_hop: 10.221.0.1`) to flip to `.3` with no BGP session drops. Results, 2026-11-25, Docker lab on amd64 (`7.3.0-ze`): discriminated RED when `compareAfterMED` disables step 6 `IGPCost` (`sha256:d174370bd0ea`, assertion 7: fell through to `winner-peer "172.30.1.3"` at step `"router-id"`); restored PASS (5m15s, ze image `sha256:c64e290d2920`) |
| 72 | bgp-route-refresh-prepend-frr | Ze (bgp-rib, bgp-route-refresh, policy statement), FRR 10.7.1 | A ROUTE-REFRESH answer runs the export policy once over the route's original input (RFC 2918 Section 4). Peer `peer1` originates 10.10.0.0/24 as a configured static `update` route with `as-path [ 64900 ]` (so ROUTE-REFRESH replays it from `bgp-rib`'s `ribOut` via `replayConfiguredSent` rather than `selectedDispatch`'s origin table), and Ze (AS 65001) exports it through `as-path-prepend 1`, so FRR holds `65001 65001 64900` after the first send. Three rounds of `clear bgp ipv4 unicast <ze> soft in` follow. FRR 10.7.1 answers each with a normal ROUTE-REFRESH because the neighbor has no `soft-reconfiguration inbound` (`peer_clear_soft`, `bgpd/bgpd.c`). Each round waits on FRR's `messageStats` for ze rather than on time. `routeRefreshSent` must rise by one, `routeRefreshRecv` by two (Ze's BoRR and EoRR), and `updatesRecv` by one, on unchanged `connectionsEstablished` and `connectionsDropped`. FRR counts each message in `bgp_process_packet` on the thread that answers vtysh, so the counted EoRR means the UPDATE before it is in FRR's table. The checker then requires exactly one path whose `aspath.string` is still `65001 65001 64900`. A refresh that runs the chain again over the bytes Ze sent shows a third 65001. A restarted session would re-send the first path, and an empty bracket would leave the old one, so both are refused before the AS_PATH is read. Results, 2026-12-02/03, Docker lab on `claude` (Linux x86_64): discriminated RED when `newSentInput` (`rib_sent_input.go`) stores post-policy `ribOutInputSharesSent` instead of distinct pre-policy bytes (`sha256:d699e1da3695`, assertion 5 round 1: `route 10.10.0.0/24 AS_PATH is "65001 65001 65001 64900", want "65001 65001 64900"`); restored PASS at `f6c7b8b7c8` (`5m32s`, `1 passed, 0 failed`, ze image `sha256:7525e0efff1a`) |
| 73 | bgp-graceful-shutdown-drain-frr | Ze (bgp-rib), FRR bgpd, alternate speaker | Stop-time BGP drain (RFC 8326 Section 4.2): on SIGTERM (`opSignal`) with `bgp drain-on-shutdown` set, FRR receives Ze's paths tagged with `GRACEFUL_SHUTDOWN` (`65535:0`, plus `LOCAL_PREF 0` on iBGP) and shifts best path to the alternate speaker before Cease 6/2 arrives |
| 74 | ospf-drain-on-shutdown-frr | Ze, FRR ospfd | Stop-time OSPFv2 drain (RFC 6987 + Q-8): on SIGTERM with `ospf drain-on-shutdown` set, FRR's LSDB holds Ze's Router-LSA with metric `65535` on non-stub and stub links and Ze's injected Type-5 externals at `16777214` (type 2) and `8388607` (type 1) while the adjacency stays Full; FRR's routing table still holds both prefixes through Ze (steered, not withdrawn), and clearing the adjacency mid-wait preserves metric `65535` after re-formation |
| 75 | ospfv3-drain-on-shutdown-frr | Ze, FRR ospf6d | Stop-time OSPFv3 drain (RFC 6987 + Q-8): on SIGTERM with `ospf drain-on-shutdown` set, FRR's LSDB holds Ze's OSPFv3 Router-LSA interface metrics and Router-referencing Intra-Area-Prefix-LSA prefixes at `65535` and Ze's injected AS-External-LSAs at `16777214` (type 2) and `8388607` (type 1) while the adjacency stays Full, and FRR's IPv6 routing table keeps both prefixes routable through Ze |
| 76 | ospf-graceful-restart-on-restart-frr | Ze, FRR ospfd (helper enabled) | Restart-kind OSPF drain (RFC 3623 Section 2.1): on `ze signal --user interop restart` with the restarter role enabled, Ze originates a Grace-LSA (reason 1, software restart) and waits for FRR's acknowledgement; FRR enters helper mode for Ze before the adjacency drops, with no `65535` MaxLinkMetric Router-LSA originated |
| 77 | isis-drain-on-shutdown-frr | Ze (L1-L2), FRR isisd (L1 narrow), FRR-sink isisd (L2 transition) | Stop-time IS-IS drain (RFC 3787 Section 4 + Q-8): on SIGTERM with `isis drain-on-shutdown` set, FRR observes the overload bit on Ze's LSP 0, wide IPv4/IPv6 IP reachability at metric `2130706432` (`0x7f000000`), and leaked narrow IP reachability at `63` while adjacencies stay Up; FRR-sink keeps every prefix (including Ze's loopback) routable through Ze, and clearing the adjacency mid-wait preserves the overload bit after re-formation |
| 78 | bgp-export-policy-reload-readvertise-frr | Ze (bgp-rib, policy statement), FRR 10.7.1 (`quay.io/frrouting/frr@sha256:e995beaa50fdc9edb35eadcfefa29b7f062cc06f2b812613789b68fa541554d2`) | Committed export-policy reload reconciliation without session restart (RFC 4271 Sections 3.1 and 9.1.3; `spec-bgp-export-policy-reload-readvertise` AC-2, AC-3). Peer `frr` originates two peer-configured static `update` routes (`10.85.1.0/24` and `10.85.2.0/24`) through `[ EXPORT-PREFIX EXPORT-ATTRS next-hop:self ]`, initially permitting both with MED `100` and community `65001:1`. Both `update` blocks remain byte-identical in `ze-reload.conf`; SIGHUP changes only `policy` (`statement EXPORT-ATTRS` MED `100 -> 200` and community `65001:1 -> 65001:2`, and `prefix-list EXPORT-ALLOW` dropping `10.85.2.0/24`). FRR 10.7.1 (`route_vty_out_detail`, `bgp_show_table`, `bgp_show_peer`, `bgp_process_packet`) observes `10.85.1.0/24` updated in place to MED `200` and community `65001:2`, `10.85.2.0/24` withdrawn from `show bgp ipv4 unicast json` beside the surviving `10.85.1.0/24`, and continuous session identity (`bgpState: Established`, `connectionsEstablished: 1`, `connectionsDropped: 0`, `opensRecv: 1`, monotonic `bgpTimerUpMsec`, strictly increased `updatesRecv`). Verified on `claude` (2026-12-03): GREEN in 3m52s (`1 passed, 0 failed`); revert discrimination (early return in `Reactor.reconcilePeerExportPolicy`) RED at assertion 6 (`route 10.85.1.0/24 MED is 100, want 200`, community `65001:1`) |
| 79 | bgp-gr-retention-bird | Ze (bgp-gr, bgp-rib), BIRD 3.4.1 | Receiving Speaker route retention, stale marking, refresh and End-of-RIB stale purge against BIRD 3.4.1 (RFC 4724 Section 4.2; `spec-single-owner-lifecycle-3-bgp-plugins` AC-15). BIRD starts with `graceful restart on`, `graceful restart time 120`, and three static IPv4 unicast routes (`10.47.1.0/24`, `10.47.2.0/24`, `10.47.3.0/24`); `bgp_postconfig` derives `gr_able = 1` per channel. After Ze establishes the session and holds all three fresh routes, the checker stages `bird-after.conf` (announcing only `10.47.1.0/24` and `10.47.2.0/24`) and a recovery flag file, then kills BIRD with `SIGKILL` (no BGP NOTIFICATION). Ze must leave Established with zero received or sent NOTIFICATIONs (`messages.received.notifications: 0`, `messages.sent.notifications: 0`, no `last-notification`, `session closed` with `reason=tcp-failure`), and hold all three routes marked stale in both `show rib bgp \| status` (`routes-in: 3`, `stale-routes: 3`, `gr-state` entry with `restart-time: 120`) and `show rib bgp \| received` (`stale: true`, `stale-level: 1`). Restarting the BIRD container runs `bird -f -R` (recovery mode, setting `BGP_GRF_RESTART` and `BGP_GRF_FORWARDING` in `bgp_prepare_capabilities`) with `bird-after.conf`; after re-establishment and End-of-RIB (`eor-received` raised), Ze must hold only `10.47.1.0/24` and `10.47.2.0/24` fresh (`routes-in: 2`, `stale-routes: 0`, `gr-state` absent) with `10.47.3.0/24` deleted. Verified on `claude` (2026-12-03): GREEN in 4m24s (`1 passed, 0 failed`, `ze: sha256:faeec844af814d3580dabf8fa134f072084eace6adce36c32f7b5c7a451157f7`, `bird: sha256:694d0f9b1c32043cb73127de835d33a3a2f4827ab3cb9c5c8163d19c0d66b06b`); mutant discrimination (`r.retainedPeers[source.owner] = false` in `retainPhysicalSourceCommand`, `ze: sha256:3cbce5881ff341fbdf6e42b5204dd1b26a679a71642a25dc19fab7c292ce079b`) RED at assertion 6 (`routes-in = 0, want 3`, `stale-routes: 0`) |
| 80 | refresh-rib-from-disable | Ze (bgp-rib, bgp-route-refresh, direct-origin external helper), FRR 10.7.1 | Reactor-answered ROUTE-REFRESH for a peer with `bus { participant /bgp/peer/peer1 { rib { from disable; } } }` (RFC 2918 Section 4, RFC 7313 Section 4; `spec-exabgp-origin-intake-compatibility` AC-20). Even with `bgp-rib` loaded, `bgp-rib` sends nothing to `peer1` and `Reactor.ResendDirectAndConfiguredForPeer` answers `peer1` directly. Three IPv4 unicast routes populate `peer1`'s Adj-RIB-Out: configured static `198.51.100.0/24`, configured `default-originate` `0.0.0.0/0`, and standing direct-origin `203.0.113.0/24` announced by the external `direct-origin` helper on peer-UP. FRR 10.7.1 runs with `log file /tmp/frr.log debugging`, `debug bgp updates in`, and no `soft-reconfiguration inbound`, so `clear bgp ipv4 unicast <ze> soft in` queues a normal ROUTE-REFRESH (`peer_clear_soft`, `bgpd/bgpd.c`; `bgp_route_refresh_send`, `bgpd/bgp_packet.c`). After confirming all three routes in FRR's BGP table and initial `/tmp/frr.log`, the checker snapshots FRR's `messageStats` and `/tmp/frr.log`, triggers the soft clear, and requires FRR's counters (`refreshAnswered`) to show `routeRefreshSent` raised, `routeRefreshRecv` raised by at least two (BoRR + EoRR), `updatesRecv` raised, and unchanged `connectionsEstablished` / `connectionsDropped`; FRR's post-clear `/tmp/frr.log` tail (`manualEORLogAfter`) must decode accepted announcements (`bgp_update`, `bgpd/bgp_route.c`) for all three prefixes (`198.51.100.0/24`, `0.0.0.0/0`, `203.0.113.0/24`), and FRR's BGP table must retain all three routes across EoRR on the same session. (Assertions only; live Docker lab run owed.) |
| 81 | bgp-enforce-first-as-frr | Ze (bgp-rib, route server client), FRR 10.7.1 (transparent route server), BIRD 3.4.1 (originating client) | The leftmost-AS check at its default (RFC 4271 Section 6.3, RFC 7606 Section 7.2). BIRD (AS 65003) sends `10.57.0.0/24` and `10.57.1.0/24` to FRR (AS 65002), which marks both clients `route-server-client` and so adds no AS of its own. FRR's outbound route-map writes 65002 in front of the control `10.57.1.0/24` only. Ze (AS 65001) declares no `role` and leaves `session enforce-first-as` unwritten. FRR must report `remoteRole` `undefined` for Ze (a Role rs-client would turn the check off), hold both prefixes and list both in its advertised routes to Ze. Ze must log `AS_PATH first AS does not match the neighbor AS`, hold the control with AS_PATH `[65002,65003]` in `show rib bgp \| received`, not hold `10.57.0.0/24` there, and keep the session. Verified 2026-12-11 in the Ze-kernel QEMU docker-lab (arm64): green with ze image sha256:aa90610754970a11; red at assertion 7 (no verdict log) with the check made never to run (`firstASPeer` returning false), ze image sha256:a4bdef284b1437c9. |
| 82 | bgp-enforce-first-as-disabled-frr | Ze (bgp-rib, route server client), FRR 10.7.1 (transparent route server), BIRD 3.4.1 (originating client) | RFC 7947 Section 2.2.2.2: the check disabled per peer. The topology of `bgp-enforce-first-as-frr`, with `session { enforce-first-as false; }` on Ze's session to FRR. After the same FRR assertions, Ze must hold `10.57.0.0/24` with AS_PATH exactly `[65003]` and the control with `[65002,65003]` in `show rib bgp \| received`, and keep the session. The exact path is what rules out a route server that prepended its own AS. Verified 2026-12-11 in the Ze-kernel QEMU docker-lab (arm64): green with ze image sha256:204c124c56147cb4; red at assertion 7 (10.57.0.0/24 withdrawn) with the enforce-first-as guard disabled, ze image sha256:53c84aee25b1901e. |
| 83 | bgp-enhanced-refresh-received-count-frr | Ze (bgp-rib), FRR 10.7.1 | A peer's `routes-received` across an RFC 7313 enhanced route refresh FRR answers, on an ipv4/unicast family configured `prefix { maximum 10; count installed; teardown true; }` (`spec-cli-command-rationalization-show-bgp-peer` AC-7, AC-9). FRR, with `bgp route-map delay-timer 0`, originates 10.74.0.0/24 to 10.74.9.0/24 through an outbound route-map that permits them. Assertion 1: Ze's row in `show bgp peer` holds `routes-received` 10, equal to `totalPrefixCounter` of FRR's `show bgp ipv4 unicast neighbors <ze> advertised-routes json`, on the first and only Established session. Assertion 2: the route-map gains `deny 10` for 10.74.7.0/24 to 10.74.9.0/24, which at delay 0 re-announces nothing (`bgp_route_map_mark_update`, `updgrp_policy_update_walkcb`). Assertion 3: `request bgp reset peer-group soft in refresh-peers ipv4 unicast` answers one `route-refresh-request` row, `requested`. Assertion 4: the capture holds FRR's EoRR. Assertion 5: `routes-received` 7, equal to FRR's advertised count. Assertion 6: FRR originates 10.74.10.0/24 to 10.74.12.0/24 and `routes-received` reaches 10, the family's maximum, equal to FRR's count. Assertion 7: FRR still holds the session Established. Assertion 8 judges the joined capture of Ze's eth0: one TCP connection, never closed, no NOTIFICATION either way (so no maximum-prefix Cease), both OPENs negotiating Enhanced Route Refresh, Ze's one normal request, and in FRR's stream the 10 routes and no withdrawal before its BoRR, then exactly the 3 denied routes withdrawn and the 7 others announced, then the EoRR, then exactly the 3 added routes. FRR answers so because it sends a BoRR on a request from a neighbor that sent the Enhanced Route Refresh capability (`bgp_route_refresh_receive`), queues an explicit withdrawal for each advertised route the policy now denies (`subgroup_announce_table`, `subgroup_process_announce_selected`, `bgp_adj_out_unset_subgroup`), and sends the EoRR once nothing is left (`bgp_generate_updgrp_packets`), read at frr-10.7.1. FRR leaves nothing to the EoRR purge, so the scenario proves the move of each re-sent route out of the stale set the BoRR filled, not the purge itself (`test/plugin/enhanced-refresh-eorr-purges-received-count.ci` proves that). Verified 2026-12-15: GREEN in 5m14s (`1 passed, 0 failed`, ze image `sha256:d192ac19681a8a1e95fcde97e861c34263852dd3854fe01c286a125bb82065b`); Red Walk 1 (AC-9, omitting `w.stale.short.remove(sk)` in `prefixSetWalk.visitShort`, ze image `sha256:a598b24f4e6aa3b89b7c0f2e31905de914a628523b9a930e81fcf2438571f0d4`) RED at assertion 5 (`Ze's row for 172.30.0.3 omits routes-received`) and assertion 8 (`unexpected NOTIFICATION within refresh session`); Red Walk 2 (AC-7, suppressing `sessionPrefixes.publishRoutes`, ze image `sha256:f4b42a0818680b37061eccdd1be54fd61a5b018557d13d6a678cc80facf65c85`) RED at assertion 1 (`routes-received 0, FRR advertised 10`). |
| 84 | bfd-shared-two-addresses-frr | Ze, FRR bfdd 10.7.1 | RFC 5882 Section 4.4: a session pinned to Ze's second address and a BGP peer that names no local address share one BFD session, while FRR runs one session to each address. After the first start and after each of five restarts, Ze's session settles Up from the pinned address, exactly one FRR session is Up, and neither side makes a transition during ten readings. The transitions before each start settles are counted in `proof.json` and not judged |
| 85 | bgp-gr-dynamic-member-as-change-frr | Ze (bgp-rs, bgp-gr, bgp-rib, bgp-adj-rib-in), FRR 10.7.1, BIRD 3.4.1 (observer) | Another AS takes the address of a listen-range member whose routes Ze retains (RFC 4724 Section 4.2). One FRR container is two routers in turn: a Prestart copies `frr.conf` (AS 65002, 10.89.1.0/24) into place at the first start and `frr-after.conf` (AS 65004, 10.89.2.0/24) at the second. Assertions 1 to 4: BIRD holds 10.89.1.0/24 with AS_PATH `65002`, and Ze negotiated a Restart Time of 3600 seconds. Assertions 5 to 8: the container is killed, Ze loses the session with no NOTIFICATION and holds the route stale (`show rib bgp \| status`, `show rib bgp \| received`), and BIRD still holds it after `request quiesce`. Assertions 9 and 10: FRR reports its session Established as AS 65004, and its log shows the Forwarding State bit set in the OPEN it sent. Assertions 11 and 12: BIRD holds 10.89.2.0/24 with AS_PATH `65004` and not 10.89.1.0/24, and so does Ze. Assertions 13 and 14: Ze received no End-of-RIB from the address and kept the same member, and the run took less than the Restart Time and the group's `connect-retry`, which are equal. With the bit clear or an End-of-RIB sent, `bgp-gr` purges the stale route by itself and the scenario would pass without the engine's purge, so `frr-after.conf` sets the bit and withholds the marker. Verified 2026-12-19 on an amd64 Linux host at commit 46be40ac91: green, and red at assertion 11 (`BIRD holds 10.89.1.0/24 beside 10.89.2.0/24`) with the call of `runRetainedPurge` taken out of `dropDepartedAS` |
| 86 | bgp-ebgp-teraplane | Ze, Teraplane | eBGP over IPv4: each side announces two routes and withdraws one, and each side's own table shows both changes |
| 87 | bgp-ipv6-ebgp-teraplane | Ze, Teraplane | The same exchange over an IPv6 session, with IPv6 routes |
| 88 | bgp-aggregate-withheld-from-contributor-frr | Ze (bgp-rib, rib, fib-kernel, connected), FRR 10.7.1 twice (A in AS 65001, B in AS 65002) | `bgp aggregate 10.246.0.0/16` with no `brief-origin-as`, while A announces 10.246.1.0/24 (RFC 9774 Sections 5.2, 6.2 and 6.3). Assertions 3 to 5: B holds the aggregate with AS_PATH `65000`, `atomicAggregate`, and Ze's AS and router ID as aggregator, and it holds A's own routes. Assertion 6: Ze's kernel discards 10.246.0.0/16 and forwards 10.246.1.0/24 to A. Assertions 7 and 8: B announces a control route after it holds the aggregate. A receives the control, and neither A's table nor its dump of the UPDATEs it received names the aggregate. Ze's export filter sets `next-hop:self`, because without it the aggregate's next hop is A's own address and RFC 4271 Section 5.1.3 alone keeps the route from A. Assertions 9 to 11: A withdraws 10.246.1.0/24. That route and the aggregate leave B's table and Ze's kernel, a second route of A's stays in both, and A is still sent no aggregate. Not yet run |
| 89 | bgp-labeled-implicit-null-frr | Ze (bgp-rib, rib, fib-kernel, connected, static), FRR 10.7.1, raw injector | FRR originates 10.203.0.0/24 and 2001:db8:203::/48 in `ipv4 labeled-unicast` and `ipv6 labeled-unicast`, so it sends both with label 3, Implicit NULL (RFC 3032 Section 2.1). The injector announces 10.204.0.0/24 with label 100 and 2001:db8:204::/48 with label 300, the control. Assertions 3 and 4: `show rib` lists the label each peer sent. Assertion 5: one read of Ze's kernel table per family holds FRR's prefix through FRR with no encapsulation, and the control with `encap mpls` and its label. Assertion 6: Ze pings an address of each FRR prefix. Assertion 7: `show errors` lists no `fib-sync-failure`. The scenario needs `mpls` of the Docker host's kernel, which the suite checks before it starts a container. Not yet run |
| 90 | bfd-network-instance-auth-bird | Ze (bfd, iface, network-instance), BIRD 3.4.1 | An authenticated BFD session (Meticulous Keyed SHA1) in the network instance `red` outlives its VRF device. Assertion 1: the session is up at both ends. Assertions 2 to 4: the checker deletes the device `red`, and for 16 readings one second apart the session of Ze stays, is down and sends no packet. BIRD then shows its session not Up. Assertions 5 and 6: the checker makes `red` again and puts eth0 back. With no command to either daemon the session of Ze comes up with the local discriminator it had and receives new packets, and BIRD shows its session Up (RFC 5880 Section 6.8.1: `bfd.AuthSeqKnown` is zero after a silence of twice the Detection Time). The scenario needs `iface-vrf` of the Docker host's kernel, which the suite checks before it starts a container. |
| 91 | bgp-local-address-dormant-frr | Ze (bgp-rib, `accept false`, explicit local IP), FRR 10.7.1 (`passive`, `timers 1 4`) | Dormant BGP peer lifecycle on local address loss and return (`spec-bgp-local-address-lifecycle`). Assertions 1 to 4: Ze and FRR establish BGP with a 4-second hold timer and Ze receives `10.249.1.0/24` in `show rib bgp \| received`. Assertions 5 to 7: the checker removes Ze's peering IP from `eth0` while `ze cli` continues over `127.0.0.1:2222`; the session ends by Hold Timer Expired (`4/0`, no administrative shutdown), Ze parks the peer in `state: idle`, `peer-state: idle-hold`, `state-reason: address-wait` with the detail naming its local address, FRR leaves Established, and Ze's RIB drops the route (`running: true`, `routes-in: 0`). Assertions 8 to 10: the checker re-adds Ze's peering IP to `eth0` with no operator command on either daemon; Ze wakes and re-establishes BGP with FRR (`connections-established >= 2`) and receives `10.249.1.0/24` again. With the address-wait gate reverted, Ze reports a connect failure instead of `address-wait` and fails assertion 5. Verified 2026-12-25 on amd64 Linux (`claude`): PASS (`1 passed, 0 failed`, 2m26s). |
| 92 | l3vpn-pe-frr | Ze (`bgp-rib`, `ldp`, `fib-kernel`, `network-instance`), FRR 10.7.1 (`bgpd`, `ldpd`, `zebra` VRFs) | Kernel L3VPN PE control plane and MPLS forwarding (`spec-vrf-8b-l3vpn-pe` AC-4). Ze and FRR run LDP and `ipv4/mpls-vpn` plus `ipv6/mpls-vpn` peers in `default`. Two customer VRFs isolate CE BGP and non-BGP customer routes with `route-distinguisher` and `route-target`. The test checks IPv4 and IPv6 forwarding over `[ldp, vpn]` stacks and per-`(VRF, AF)` Linux `OpPop` entries. It verifies VRF isolation for disjoint Route Targets and fails red when RT import is reverted. Verified on Linux against FRR 10.7.1: LDP, MP-BGP VPNv4/VPNv6, distinct + overlapping VRF MPLS pings, and cross-VRF isolation pass; vacuity RED control passes. |
| 93 | l3vpn-pe-vpp-frr | Ze (`bgp-rib`, `ldp`, `fib-vpp`, `network-instance`), VPP v26.06, FRR 10.7.1 (`bgpd`, `ldpd`, `zebra` VRFs) | VPP L3VPN PE control plane and MPLS DEAG forwarding (`spec-vrf-8b-l3vpn-pe` AC-4). Runs the same VRF and LDP backbone topology as `l3vpn-pe-frr` with Ze on `interface backend vpp`. Proves per-`(VRF, AF)` VPP DEAG `OpPop` entries (`0.0.0.0/0` and `::/0`) and `[ldp, vpn]` `FibPath` stacks. Checks IPv4 and IPv6 forwarding between Ze VRF ports and FRR CE VRFs. Fails red when RT import is reverted. Verified on Linux against VPP v26.06 and FRR 10.7.1: LDP over LCP TAP, VPP DEAG `OpPop`, VPP table `1001`/`1002` MPLS imposition, and dual-stack VRF pings pass. |
| 94 | bgp-llgr-stale-received-frr | Ze (bgp-gr, bgp-rib, static), FRR 10.7.1 three times (`frr` in AS 65001, `frr-backup` in AS 65002, `frr-sink` in Ze's AS 65000) | A route received with LLGR_STALE (RFC 9494 Sections 4.3 and 4.6; `spec-bgp-graceful-restart-rfc-defects-2-llgr-egress` AC-8 (b)). Assertions 1 to 4: the sessions are up, LLGR was exchanged with `frr`, and `frr-backup` and `frr-sink` exchanged neither GR nor LLGR. Assertions 5 to 8, phase 1: Ze holds 198.51.100.0/24 from both sources, LLGR_STALE on the path of `frr` alone, and selects the longer path; `frr-sink` holds it with AS_PATH `65002 65002 65002`. Assertions 9 to 13, phase 2: `frr-backup` withdraws, Ze selects the stale path, and neither `frr-sink` nor `frr-backup` holds the prefix. Both hold the control 203.0.113.0/24, `frr-backup` with community 65001:100 and `frr-sink` with none. Assertions 14 to 17, phase 3: a reload adds `advertise-llgr-stale enable` to the peer `sink`. `frr-sink` holds the stale path with AS_PATH `65001`, LOCAL_PREF 0 and exactly `llgrStale` and `noExport`, on the session of phase 1, and `frr-backup` still does not hold the prefix. Each fix removed in turn fails it: the ingress mark (assertion 6), the withholding from an internal (11) and from an external neighbor (12), the kept NO_EXPORT (15) and the kept LLGR_STALE (15). Verified 2026-12-28 on the `ze` Colima profile (arm64): PASS (`1 passed, 0 failed`, 1m33s) |
| 95 | bgp-gr-restart-marker-order-frr | Ze (bgp-rib, bgp-gr, rib, connected, fib-kernel), FRR 10.7.1 (helper), two raw speakers | `request restart` beside a graceful restart helper, with 3,000 routes (RFC 4724 Section 4; `spec-bgp-graceful-restart-rfc-defects-2-restart-marker` AC-1 and AC-5). In both sessions the one End-of-RIB of Ze follows its last route. "The End-of-RIB of a restarted Ze against FRR and BIRD" above has the claims and what makes each one red. Verified 2026-12-30 on Linux (amd64): PASS (6m32s). Red at assertion 6 when the marker does not wait for the first routes |
| 96 | bgp-gr-restart-marker-order-bird | Ze (bgp-rib, bgp-gr, rib, connected, fib-kernel), BIRD 3.4.1 (helper), two raw speakers | The same scenario with BIRD as the helper. Verified 2026-12-30 on Linux (amd64): PASS (3m10s). Red at assertion 6 when the marker does not wait for the first routes |
| 97 | bgp-gr-helper-timers-frr | Ze (bgp-rib, bgp-gr, bgp-rs, bgp-rr), FRR 10.7.1 (restarting neighbor, `bgpd -K`), three raw speakers | How long Ze keeps the routes of a neighbor that restarts (RFC 4724 Section 4.2, RFC 9494 Section 4.2; `spec-bgp-graceful-restart-rfc-defects` AC-13, AC-15, AC-27 (a) and (b)). "Ze as the helper of FRR and BIRD" above has the claims and what makes each one red. Verified 2026-12-30 on Linux: PASS, and red as wanted with one break |
| 98 | bgp-gr-helper-timers-bird | Ze (bgp-rib, bgp-gr, bgp-rs, bgp-rr), BIRD 3.4.1 (restarting neighbor, `bird -R`), three raw speakers | The same scenario with BIRD as the restarting neighbor. Verified 2026-12-30 on Linux: PASS, and red as wanted with two breaks |
| 99 | bgp-gr-restart-state-planned-frr | Ze (bgp-rib, bgp-gr, rib, connected, fib-kernel), FRR 10.7.1 (`bgpd -K`), one raw speaker | The Restart State bit after `request restart` with a Restart Time of zero, and a neighbor that restarts too and does not wait for Ze (RFC 4724 Sections 3 and 4.1; `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding` AC-13, with `restart-time 0` only: no scenario has a `long-lived` block alone, an empty `graceful-restart` block, or a Ze that is back after its Restart Time). "What Ze does after its own restart, beside FRR and BIRD" above has the claims. Verified 2026-12-30 on Linux: PASS. Red the same day, on the same tree: at assertion 8 when Ze leaves the Restart State bit clear, and at assertion 9 when FRR starts without `-K` |
| 100 | bgp-gr-restart-state-planned-bird | Ze (bgp-rib, bgp-gr, rib, connected, fib-kernel), BIRD 3.4.1 (`bird -R` at its second start), one raw speaker | The same scenario with BIRD. Verified 2026-12-30 and 2026-12-31 on Linux: PASS. It failed as wanted on 2026-12-31, at assertion 8, when Ze never set the Restart State bit |
| 101 | bgp-gr-restart-state-crash-frr | Ze (bgp-rib, bgp-gr, rib, connected, fib-kernel), FRR 10.7.1 (helper), one raw speaker | The Restart State bit set and the Forwarding State bit clear after SIGKILL, and again after SIGTERM: FRR drops the routes it kept and sends its own at once, and both sides converge (AC-14 of the same spec). Verified 2026-12-30 on Linux: PASS. One break ran the same day, on the same tree: Ze set the Forwarding State bit with no planned restart. It was red at assertion 3 already, at the first start of Ze. On 2026-12-31 the scenario passed again, and failed as wanted at assertion 10 when Ze set the bit only at a start after an earlier run |
| 102 | bgp-gr-restart-state-crash-bird | Ze (bgp-rib, bgp-gr, rib, connected, fib-kernel), BIRD 3.4.1 (helper), one raw speaker | The same scenario with BIRD. Verified 2026-12-30 on Linux: PASS. Red the same day, on the same tree, at assertion 10, the start after the SIGKILL, when Ze leaves the Restart State bit clear |
| 103 | bgp-gr-default-deferral | Ze (bgp-rib, bgp-gr, rib, connected, fib-kernel), FRR 10.7.1, BIRD 3.4.1 | After `request restart` neither neighbor gets an UPDATE before both sent their End-of-RIB, and each then gets only the final choice of Ze (AC-11 of the same spec). Verified 2026-12-30 on Linux: PASS. Red at assertion 5 on 2026-12-31 when Ze does not wait by default |
| 104 | bgp-gr-restart-bits-frr | Ze (bgp-rib, bgp-gr, bgp-route-refresh, rib, connected; fib-kernel from its fifth start on), FRR 10.7.1 (helper), one raw speaker | What FRR keeps of a restarted Ze (RFC 4724 Section 4.2, RFC 9494 Section 4.2, RFC 7313 Section 4; `spec-bgp-graceful-restart-rfc-defects`, parts of AC-12, AC-14 and AC-33). "What a helper keeps of a restarted Ze, by its Forwarding State bits" above has the claims and what makes each one red. Passed on 2026-12-30 on Linux, and failed as wanted with six breaks |
| 105 | bgp-gr-restart-bits-bird | Ze (bgp-rib, bgp-gr, bgp-route-refresh, rib, connected; fib-kernel from its fifth start on), BIRD 3.4.1 (helper), one raw speaker | The same scenario with BIRD as the helper. Passed on 2026-12-30 on Linux, and failed as wanted with five breaks |
<!-- source: test/interop/scenarios/ -- scenario directories -->
<!-- source: internal/le/interoplab/bgp/register_local_address_dormant_frr.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_local_address_dormant_frr.go -- checkLocalAddressDormantFRR -->
<!-- source: internal/le/interoplab/bgp/check_local_address_dormant_frr_predicate.go -- decodeLocalAddressDormantZePeer, requireLocalAddressDormantZeUp, requireLocalAddressDormantZeWaiting, requireLocalAddressDormantFRRUp, requireLocalAddressDormantFRRDown, requireLocalAddressDormantZeRoute, requireLocalAddressDormantZeRIBEmpty -->
<!-- source: internal/le/interoplab/bgp/register_bfd_network_instance_auth.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_bfd_network_instance_auth.go -- checkBFDNetworkInstanceAuth, holdBFDInstanceQuiet, requireBFDInstanceBack -->
<!-- source: internal/le/interoplab/bgp/register_labeled_implicit_null.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_labeled_implicit_null.go -- checkLabeledImplicitNull -->
<!-- source: internal/le/interoplab/bgp/check_labeled_implicit_null_predicate.go -- requireReceivedLabel, requireKernelLabels, requireNoFIBSyncFailure -->
<!-- source: internal/le/interoplab/bgp/register_aggregate_frr.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_aggregate_frr.go -- checkAggregateFRR, requireAggregateWithheld -->
<!-- source: internal/le/interoplab/bgp/check_aggregate_frr_predicate.go -- requireAggregateReceived, requireKernelPrefixRoutes, dumpAnnouncedPrefixes -->
<!-- source: internal/le/interoplab/bgp/register_bfd_shared_addresses.go -- init -->
<!-- source: internal/le/interoplab/bgp/register_gr_member_as_change_frr.go -- init -->
<!-- source: internal/le/interoplab/bgp/prepare_gr_member_as_change_frr.go -- prepareGRMemberASChangeFRR -->
<!-- source: internal/le/interoplab/bgp/check_gr_member_as_change_frr.go -- checkGRMemberASChangeFRR -->
<!-- source: internal/le/interoplab/bgp/check_gr_member_as_change_frr_predicate.go -- requireGRMemberASChangeTable, requireGRMemberASChangeSession, requireGRMemberASChangeForwarding, requireGRMemberASChangeLost, requireGRMemberASChangeRetained, requireGRMemberASChangeSecondUp, requireGRMemberASChangeMargin -->
<!-- source: internal/le/interoplab/bgp/register_enhanced_refresh_count.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_enhanced_refresh_count.go -- checkEnhancedRefreshCountFRR, runEnhancedRefreshCountStages, waitEnhancedRefreshCounts, waitEnhancedRefreshEoRR, judgeEnhancedRefreshCountCapture -->
<!-- source: internal/le/interoplab/bgp/check_enhanced_refresh_count_predicate.go -- decodeEnhancedRefreshZeRow, decodeFRRAdvertisedCount, enhancedRefreshRequested -->
<!-- source: internal/le/interoplab/bgp/check_enhanced_refresh_count_wire.go -- requireEnhancedRefreshCountExchange, enhancedRefreshEoRRSent -->
<!-- source: internal/le/interoplab/bgp/register_refresh_rib_from_disable.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_refresh_rib_from_disable.go -- checkRefreshRIBFromDisableFRR, runRefreshRIBFromDisableProcess -->
<!-- source: internal/le/interoplab/bgp/check_refresh_rib_from_disable_predicate.go -- frrDecodedAcceptedAnnouncement, requireRefreshRIBFromDisableDecoded, requireRefreshRIBFromDisableSessionUnchanged -->
<!-- source: internal/le/interoplab/bgp/register_gr_retention_bird.go -- init -->
<!-- source: internal/le/interoplab/bgp/prepare_gr_retention_bird.go -- prepareGRRetentionBIRD -->
<!-- source: internal/le/interoplab/bgp/check_gr_retention_bird.go -- checkGRRetentionBIRD -->
<!-- source: internal/le/interoplab/bgp/check_gr_retention_bird_predicate.go -- decodeGRRetentionPeerDetail, requireGRRetentionNoNotification, requireGRRetentionCleanTCPDropLogs, decodeGRRetentionRIBStatus, requireGRRetentionRIBStatus, requireGRRetentionReceivedRoutes -->
<!-- source: internal/le/interoplab/bgp/check_export_policy_reload.go -- checkExportPolicyReloadFRR, waitExportPolicyReloadNeighbor -->
<!-- source: internal/le/interoplab/bgp/check_export_policy_reload_predicate.go -- exportPolicyReloadRouteVerdict, exportPolicyReloadTableVerdict, decodeExportPolicyReloadNeighbor, exportPolicyReloadSessionKept -->
<!-- source: internal/le/interoplab/bgp/register_export_policy_reload.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_route_refresh_prepend.go -- checkRouteRefreshPrependFRR, waitRefreshCounters -->
<!-- source: internal/le/interoplab/bgp/check_route_refresh_prepend_predicate.go -- refreshPrependASPathVerdict, decodeRefreshCounters, refreshAnswered -->
<!-- source: internal/le/interoplab/bgp/register_fib_depth.go -- init -->
<!-- source: internal/le/interoplab/bgp/check_fib_depth.go -- checkECMPFRR, checkRecursiveNHFRR, checkIGPCostBIRD -->
<!-- source: internal/le/interoplab/bgp/check_session_protection.go -- checkSessionProtection, sessionProbeScript -->
<!-- source: internal/le/interoplab/bgp/check_session_protection_predicate.go -- parseSessionProbe, coppUnknownSourceDrops -->
<!-- source: internal/le/interoplab/bgp/check_paths_limit_receive.go -- checkPathsLimitReceive, decodePathsLimitReceive, requirePathsLimitReceive -->
<!-- source: internal/le/interoplab/bgp/check_paths_limit_best_path.go -- checkPathsLimitBestPath, decodeFRRPathsByMED -->
<!-- source: internal/le/interoplab/bgp/check_route_server_control_community.go -- checkRouteServerControlCommunity, requireRouteServerControlRemoved -->
<!-- source: internal/le/interoplab/bgp/check_enforce_first_as.go -- enforceFirstASRelayOperations, enforceFirstASDefaultOperations, enforceFirstASDisabledOperations -->
<!-- source: test/interop/scenarios/ -- scenario directories -->
<!-- source: internal/le/interoplab/bgp/check_route_server_replacement.go -- checkRouteServerReplacement, waitBIRDReplacement, holdBIRDASPath -->
<!-- source: internal/le/interoplab/bgp/check_ldp_init_unknown_tlv.go -- checkLDPInitUnknownTLV, ldpInitRewrite -->
<!-- source: internal/le/interoplab/bgp/check_ldp_backoff_clear.go -- checkLDPBackoffClear, requireLDPBackoffReleased, requireLDPRedialWithin -->
<!-- source: internal/le/interoplab/bgp/check_rapid_reconnect_initial_sync.go -- checkRapidReconnectInitialSync, requireRapidReconnectNeighbor, requireRapidReconnectRoutes -->
<!-- source: internal/le/interoplab/bgp/check_peer_stops_reading.go -- checkPeerStopsReading, observePeerStopsReadingClose, peerStopsReadingCloseVerdict, bgpSocketUnsentOctets, birdShownRouteCount -->
<!-- source: internal/le/interoplab/bgp/check_panic_cease.go -- checkPanicCease, frrReceivedCeaseUnspecific -->
<!-- source: internal/le/interoplab/bgp/names.go -- scenarioBGPLSReceiveGoBGP, gobgpAFIBGPLS, gobgpSAFIBGPLS, bgplsReceivedNodeControl, bgplsReceivedLinkControl, bgplsReceivedNodeSurvivor, bgplsReceivedNodeMalformed -->
<!-- source: internal/le/interoplab/bgp/checkers.go -- scenarioOperations -->
<!-- source: internal/le/interoplab/bgp/check_extras.go -- scenarioExtras -->

### Running

```bash
./le test integration interop
INTEROP_SCENARIO=bgp-ebgp-ipv4-frr ./le test integration interop
VERBOSE=1 ./le test integration interop
NO_BUILD=1 ./le test integration interop
FRR_IMAGE=quay.io/frrouting/frr:10.3 ./le test integration interop
BUILD_TIMEOUT=7200 ./le test integration interop
```

Interop tests require Docker and are not part of the offline precommit gate.
They are a separate protocol-validation action.

The first run cross-compiles the lab binaries on the host, then builds the Docker
images. No `Dockerfile.ze` carries a Go compiler: each one is an Alpine (`alpine:3.24.3` in the BGP, IPsec, L2TP, PPPoE, RADIUS and RSVP-TE labs)
base, one `apk add`, and a `COPY` of a binary the suite's preflight has already
written into the build context (`internal/le/interoplab/zebuild.go`,
`StageBinaries`). Each lab declares the binaries it needs beside the images it
needs, and the bgp lab declares three. Its scenarios also run the harness
from inside the container: a linux `le` built by `internal/le/linuxle`
(`linuxle.Base`), staged at `bin/interop/le-linux` and copied to
`/usr/local/bin/le`. The third is the daemon built with `ze_le` added to
`DaemonBase`, staged at `bin/interop/ze-le-linux` and copied to
`/usr/local/lib/ze-le/ze`, outside `PATH`: only a scenario holding a
`ze-le-daemon` file runs it (see "Optional sidecars"). Harness peers start with entrypoint `le` and a command that
begins `test` (`le test interop-bgp speaker ...`). The image holds no program
under a retired harness name, so a scenario `ze.conf` that still runs one fails
to start it.

Each `LabBinary` defaults to compiling `./cmd/ze`. Its optional `Package`
names a standalone Go package instead. The L2TP relay uses that declaration,
so the RFC recorder's inherited Go overlay reaches the binary Docker copies.
Docker does not compile a separate relay source tree. The L2TP runner resolves
staged binaries from the selected images' registrations. Its full
`LabBinaries` inventory also drives the ignore-file checks.

The IPsec suite also gets its staged binaries from the image registrations.
Its strongSwan image declares `ipsec-peerform`, built from
`./internal/le/interoplab/ipsec/peerform` at
`bin/interop-ipsec/ipsec-peerform-linux`. The image copies that staged binary
to `/usr/bin/ipsec-peerform`.
<!-- source: internal/le/interoplab/ipsec/ipsec.go -- LabBinaries -->
<!-- source: internal/le/interoplab/ipsec/register_images.go -- init -->
<!-- source: test/interop-ipsec/Dockerfile.strongswan -- ipsec-peerform -->

A declaring lab can supply `PrepareOverlay` for one binary. It returns a Go
overlay path and cleanup function. Staging runs cleanup after the compile,
including a failed compile. Preparation and cleanup failures stop the run.
Staging composes the replacement map with any inherited `GOFLAGS` overlay and
normalizes paths against the compiler's checkout directory. Different
replacements for the same source are refused, including relative and absolute
aliases.

The combined overlay is a command-local build flag. Inherited flags and
process-global `GOFLAGS` stay unchanged. A binary without this callback retains
its inherited build inputs. The L2TP scale daemon alone declares the allocator
callback. Staging removes its replacement files and combined map after the
compile.
<!-- source: internal/le/interoplab/zebuild.go -- LabBinary, stageBinary -->
<!-- source: internal/le/interoplab/zebuild_overlay.go -- prepareLabBinaryOverlay, readLabOverlay, writeMergedLabOverlay -->
<!-- source: internal/le/interoplab/l2tp/l2tp.go -- runAt, LabBinaries, binariesForImages -->
<!-- source: internal/le/interoplab/l2tp/register_images.go -- init -->

Measured on 2026-09-06 on a 32-core workstation: 6.1s and 4.8s for the two
cross-compiles against a warm `cache/go-cache`, at a peak resident set of 1.03
GiB and 0.98 GiB, then 54.7s for the `docker build`, which is now context
transfer rather than compilation.

Measured again on 2026-10-09 on the same workstation, from a `git archive`
export of 1cfc44afd7 with an empty `cache/go-cache`, while other sessions ran
labs: `INTEROP_SCENARIO=as-path-prepend-two-octet-peer ./le test integration interop`
reported `1 passed, 0 failed` in 9m27s of wall time, which includes building
the launcher itself from cold. The staged binaries were written about 18s and
9s apart. The largest process of the whole run peaked at 1524736 KiB
(1.45 GiB) under `/usr/bin/time -v`. A separate `docker build` of
`test/interop/Dockerfile.ze` over those staged binaries took 199.4s at a load
average of 65, with the client peaking at 48.5 MiB, so the time is the
contended daemon rather than any compile. Inside that image `ze --version` and
`le test` both ran, and `/etc/alpine-release` read `3.21.7`.

The shape before 2026-09-06 is what those numbers are read against. `Dockerfile.ze`
copied the whole tree and compiled ze twice with no cache mount. One colima VM of
2 CPUs and 2 GB built it in 2m48s on 2026-09-04, and the same VM took 40m39s for
it earlier that day, when the host disk was full and the guest was thrashing. On
2026-09-06 the kernel killed that build three times on an idle 31 GiB
workstation, once with 23 GiB free and nothing else running, so the compiler in
the container was the thing that did not fit rather than the machine being busy.

A consequence: `docker build -f test/interop/Dockerfile.ze .` on a clean checkout
now fails at the `COPY` until `./le test integration interop` has run its preflight.
Each converted Dockerfile's header names the action that writes its binary.

`Docker.Build` never hands docker the context as a directory. Ze walks it,
applies its ignore file, writes it as a tar stream, and runs
`docker build -f <Dockerfile inside the context> -` with that stream on stdin.
The reason is the macOS host. There the QEMU guest sees the checkout over 9p,
and QEMU's darwin 9p backend answers `llistxattr` and `lgetxattr` on a symlink
with ELOOP. BuildKit's directory walker accepts only ENOTSUP from those calls,
so a guest build whose context held a symlink (the checkout's `cache`, the
migrated `tmp/` children) failed with `too many levels of symbolic links`,
even with `cache/` in `.dockerignore`. Ze's walk reads each entry with lstat
and readlink and sends a symlink as a link entry, never following it, and it
reads no extended attribute. The ignore file is the one Docker would read:
`<Dockerfile>.dockerignore` beside the Dockerfile wins over the context's
`.dockerignore`. An excluded directory is not entered unless a `!` pattern
could match inside it, and the Dockerfile and the ignore file are always
sent. Owners are sent as root, as the docker CLI sends them. A socket is
skipped, also as the docker CLI does, while a device or a named pipe fails
the build with its path. A Dockerfile outside the context is refused, because
the stream carries the context alone. A context named through a symlink to
its directory (a migrated `tmp/` child) is resolved before the walk, as the
docker CLI resolves it, so its contents are sent rather than an empty
archive. A walk that fails part way fails the build with its cause. Docker
may still build an image from the part it read, so that failure also
releases the build's own tag, and the image is never answered as built. A
named context (`--build-context`) is still passed as a path.
<!-- source: internal/le/interoplab/docker_build_context.go -- prepareBuildContext, contextIgnoreMatcher, streamBuildContext, writeEntry -->
<!-- source: internal/le/interoplab/docker.go -- Build -->

Each build is bounded at 90 minutes, and `BUILD_TIMEOUT` sets that bound in whole
seconds for a machine slower or faster than that one. The bound stops a wedged
Docker daemon and is not a budget for the build, so a build that finishes returns
at once and a generous bound costs nothing. A value that does not parse, or that
is not positive, keeps the 90 minutes.

An image that needs more than the machine bound declares its own
`ImageBuild.Timeout`. The build runs under the larger of that field and the
machine bound, so the field only ever lengthens the bound and a value below it
changes nothing; `BUILD_TIMEOUT` stays the one knob that lowers it. No suite
declares one. The PPPoE suite did until 2026-09-04: 10 minutes for its ze image,
15 for accel-ppp and 10 for the client, each written when the shipped default was
10 minutes and each a cap once the default became 90, because the field then
replaced the machine bound instead of raising it. The VPP lab image
(`internal/le/build/vpp`, `imageRecipe`) declares 45 minutes, which is below
the machine bound and so changes the bound only where `BUILD_TIMEOUT` is lower.

Subsequent runs with `NO_BUILD=1` skip rebuilds. Once the images exist, the full
suite takes roughly 5-10 minutes depending on session establishment times.
<!-- source: internal/le/interoplab/docker.go -- dockerBuildTimeoutDefault, buildTimeout -->
<!-- source: internal/le/interoplab/zebuild.go -- StageBinaries, LabBinary -->

### The persistent image cache

An image whose build is expensive opts into a persistent cache on the machine
`le` runs on, with `ImageBuild.Cache`. Today only the VPP lab images opt in
(`ze-vpp-pppoe-lab` and its metadata counterfactual): their build compiles VPP
for about twenty minutes, and `./le test qemu docker-lab` opens its Docker
host guest's disk with `snapshot=on`, so the guest's own image store is gone
after every shutdown. No other lab image opts in, because the key hashes the
whole build context on every `Build`.

The cache is one `docker image save` archive per key, in `docker-image/` under
the per-user cache (`$XDG_CACHE_HOME/ze`, else `~/.cache/ze`, the target the
checkout's `cache/` link names). The docker CLI writes and reads the archive on
its own side, so a daemon reached through a forwarded socket still saves to and
loads from the `le` machine. No `./le scratch` clean or trim reaches it, the same
as the docker-host image cache beside it; an entry is removed by hand.

The key is the SHA-256 of everything that decides the image: the Dockerfile's
place and the main context exactly as `Build` streams it (the same walk, its
ignore file applied, each entry's name, type, link, mode, size and bytes, but
not its modification time), each named context whole, the target, the build
arguments in order, and the architecture the Docker daemon builds for. Owner
labels and tags are not inputs. An input the context does not carry, such as a
distribution package a `RUN apt-get install` fetches, is not in the key either:
an entry keeps the packages of the build that made it, as Docker's own layer
cache does.

An image compiled for the build host's CPU sets `ImageBuild.HostCPUSpecific`,
and its key also carries the CPU identity of the `le` machine: on Linux the
first processor's vendor, family, model, model name and flags (x86) or
implementer, architecture, variant, part and features (arm64) from
`/proc/cpuinfo`, on macOS the `machdep.cpu.brand_string`, `hw.cpufamily` and
`hw.cpusubfamily` sysctls and an Intel Mac's feature lists. The VPP image is
one (`VPP_BUILD_NATIVE_ONLY=ON`). The `le` machine's CPU stands for the Docker
host's because the lab's daemon runs on that machine or in a VM it runs with
its own CPU (`docker-lab` boots its guest with `-cpu max` under KVM or HVF).
The cache is not used, and the image is built, when that cannot be shown: a
daemon of another architecture than `le`'s (it runs emulated), an endpoint
that is neither a local socket nor a loopback address, or a CPU identity that
cannot be read. One progress line names the reason.

A run takes the key's lock first, so a second run needing the same build waits
for the first and then loads what it saved. A hit runs `docker image load`
through the same CLI and endpoint, then builds a one-line Dockerfile `FROM` the
loaded image, which compiles nothing and gives the image this run's owner
labels, the shared `Tag` and a new run-owned tag, exactly what a build answers:
the loaded image carries the labels of the run that built it, and the orphan
sweep would otherwise remove a run-owned tag on it as abandoned. The result
says `cached`, and the progress stream prints
`interop: image <name> loaded from the image cache, key <key> (<ID>)`. A miss
builds, then saves the built image ID to a partial file in the cache directory
and renames it into place, so an entry that exists is whole; the next run of
the same key, holding its lock, removes a partial file a killed run left. The save runs
without the run's cancellation, so a build reaches the cache once it completes,
and a save that fails prints a warning with the cause and the fix and leaves
the build answered. An entry Docker refuses to load is removed, the image is
built and saved again, and the progress stream says so.
<!-- source: internal/le/interoplab/docker_image_cache.go -- buildCached, imageCacheKey, dockerHostCPU, loadCachedImage, relabelCachedImage, saveCachedImage -->
<!-- source: internal/le/interoplab/host_cpu.go -- cpuinfoIdentity -->


### Source-built peers

Owner decision (`ai/META-DECISIONS.md`): every third-party lab peer runs its latest stable upstream
release. A peer that publishes no stable release is built from source, and only
from source less than one month old. Two do today: tac_plus-ng
(`test/interop-tacacs/Dockerfile.tacplusng`, used by
`internal/component/tacacs/tacplusng_docker_test.go`) and freeRouter
(`test/interop-rsvpte/Dockerfile.freertr` for the RSVP-TE suite, and
`test/interop/Dockerfile.freertr` for the perf DUT).

The Dockerfile is the declaration, and no list of peers exists beside it. A
source-built peer's Dockerfile carries Docker build arguments that its own build
also reads:

| Build argument | Meaning |
|----------------|---------|
| `ZE_SOURCE_REPOSITORY` | The upstream GitHub repository, `owner/name` |
| `ZE_SOURCE_COMMIT` | The pinned upstream commit, the full hex id the codeload URL fetches |
| `ZE_SOURCE_DATE` | That commit's committer date, RFC 3339 |
| `ZE_SOURCE_CHECKOUT` | Instead of a pin: the named build context that holds a local checkout the build follows |

`Docker.Build` is where every lab image is built (a suite, a labtest
`Spec.Dockerfile`, the perf DUTs), and it calls `RequireFreshSource` before
`docker build` runs:

- A pinned commit more than one calendar month old refuses the build. The
  refusal names the Dockerfile, the commit, its date and age, and the command
  that moves it: `./le lab pin update dockerfile <Dockerfile>`. Bump asks the
  GitHub API for the newest commit of the default branch and rewrites
  `ZE_SOURCE_COMMIT` and `ZE_SOURCE_DATE`. The next image build is the proof
  that the new source still builds and that a Ze patch, such as the two under
  `test/interop-rsvpte/freertr/`, still applies.
- A followed checkout (the perf DUT's `freertr` context, `FREERTR_DIR`,
  default `../rtr`) whose HEAD commit is more than one month old is updated
  first: `git fetch`, then `git merge --ff-only @{upstream}`. A checkout holding
  uncommitted changes is never touched: the build is refused, naming the
  changes and `git -C <checkout> pull --ff-only` as the fix. A fetch or a
  fast-forward that fails refuses the build the same way.
- A Dockerfile that declares `ZE_SOURCE_REPOSITORY` with neither a complete
  pin nor a checkout is refused, so a half-declared pin never builds unjudged.
<!-- source: internal/le/interoplab/sourcepin.go -- ParseSourcePin, RequireFreshSource, freshenCheckout -->
<!-- source: internal/le/interoplab/docker.go -- Build -->

### Lab pins against upstream

`./le lab pin check` lists every lab peer pin the tree holds and compares each
with upstream's latest stable release. It is a report over the network, never a
commit gate. The pins are derived from the files that carry them, under `test/`
and `internal/` (vendor and testdata trees skipped):

| Pin | Read from | Upstream asked |
|-----|-----------|----------------|
| Image tag | `FROM` in a Dockerfile (not a stage name, not `scratch`), an image string literal in Go (an official image with no repository path, such as `alpine:3.24.3`, only with a dotted version tag on a line whose code names an image). Comments are never read: a comment that quotes an image, or an example of what is not one, pins nothing. Also a scenario's `*-image` file | The registry's OCI tag list, with the anonymous token it offers (Docker Hub, ghcr.io, quay.io) |
| Go module | `go install <path>@<version>` in a Dockerfile, or `go mod download <path>@<version>` where the build patches the release source before compiling it (StayRTR) | `proxy.golang.org`, including the next major version paths, since `@latest` of a `/v3` path never names v4 |
| Git tag | `git clone --branch <tag> https://github.com/...`, a codeload or archive tag URL | The GitHub repository's latest release |
| Source commit | `ZE_SOURCE_COMMIT` | The newest commit of the default branch |

An image tag is compared only with tags of its own shape (the same prefix,
number count and suffix), so `golang:1.25-alpine` is judged against
`1.27-alpine`, never `1.27.1-trixie`, and a pre-release never wins. A moving tag
such as `latest` is reported `floating` with the newest plain release beside it.
An upstream that does not answer leaves its row `unresolved` with the cause.
<!-- source: internal/le/lab/pin/scan.go -- Scan -->
<!-- source: internal/le/lab/pin/scan.go -- literalPins, withoutComments -->
<!-- source: internal/le/lab/pin/upstream.go -- registryTags, goLatest, latestTag -->

### A package test's own server container (labtest)

A package `_test.go` that needs one real server, such as stayrtr for the RPKI
client, starts it with `labtest.Start(t, spec)` from
`internal/le/interoplab/labtest`, never with its own `exec.Command("docker")`.
`Start` pulls the image unless it is digest-pinned (`name:tag@sha256:...`)
and the daemon already holds it, since the digest makes the local copy exactly
the named image and a host holding it then runs offline; a tag can move, so a
tag reference is always pulled. It then starts one labeled container through
`Docker.RunDetached` (so a sweep removes it when the test binary is killed),
answers the host address the server listens on, and returns only once
`Spec.Ready` accepts that address. `Spec.Port` names the container port with
its transport, `interoplab.TCPPort(3323)` or `interoplab.UDPPort(123)`, and a
port with no transport is refused before any docker command runs. The
container either publishes that port on the host loopback at a port the daemon
picks (`Docker.PublishedPort` reads which, under the same transport), or runs
on the host network (`Spec.HostNetwork`) where it listens on `127.0.0.1:Port`
and reaches a listener the test opened. `Spec.Entrypoint` replaces the image's
entry point, for an image whose entry point writes its own configuration and
ignores the command. `t.Cleanup` writes the log tail of a failed test, then
removes the container.

| Machine state | What the test does |
|---------------|--------------------|
| No `docker` binary | skips, naming the install route; fails under `ZE_REQUIRE_DOCKER=1` |
| `docker info` fails | fails, naming the probe error |
| The image cannot be pulled | fails; under the `live` tag it skips an ad hoc run and fails under `ZE_REQUIRE_DOCKER=1` (owner decision Q-6, `pull_live.go`) |
| A `Spec.Dockerfile` image does not build | fails, naming the image, the Dockerfile and the `docker build` command that shows the failing step |
| The container does not start, or `Ready` never accepts | fails, then the log tail follows |

Two package tests start their server this way. The RPKI live tests start
stayrtr over TCP (`internal/component/bgp/plugins/rpki/rpki_live_test.go`, tag
`live`). The NTP client tests start chrony (`dockurr/chrony:4.9`) over UDP
(`internal/plugins/ntp/ntp_chrony_docker_test.go`, tag `docker`) and run
`syncWorker.doSync` with the real query: a server on its local reference at
stratum 7 is accepted and reported at stratum 7 with a near-zero offset, and a
server with no synchronised source (leap indicator 3, stratum 0 on the wire)
is rejected with no clock step. The container reads the host's own kernel
clock, so the offset is bounded, never a configured value.

A server with no published image is built from its Dockerfile:
`Spec.Dockerfile` names it from the module root, and `Start` then builds
`Spec.Image` through `Docker.Build`, with the Dockerfile's directory as the
context, instead of pulling it, and releases the tag the run owns after the
container is removed; a build that fails fails the test. A server no probe from
the host can observe, such as a UDP listener behind a published port that
accepts datagrams before the server binds, names `Spec.ReadyInContainer`
instead of `Spec.Ready`: a command run in the container whose exit 0 is ready.
A test that reads what the server wrote calls `labtest.StartContainer`, which
answers the `Container` with its address and `Container.Exec`. The flow-export
collector tests run this way (`internal/plugins/flowexport/collectors_docker_test.go`,
tag `docker`): nfcapd/nfdump and sflowtool built from
`test/interop-flowexport/Dockerfile.collectors`, ready once the collector's
socket is in the container's UDP table, their decoded records read with
`docker exec` (`docs/architecture/flowexport/flow-export-1-counter-export.md`,
"Independent collector tests").

A package test whose real peer is a client, against a server the test runs
in-process, runs it with `labtest.Run(t, client)`. `Run` pulls the image as
`Start` does, runs
one labeled container to its exit through `Docker.RunOneShot`, and answers the
client's stdout, stderr and exit code, a non-zero exit included, so a test can
assert a refused request. `Client.HostNetwork` puts the client in the host's
network namespace (`OneShotContainer.Network`), where it reaches the test's
listener on `127.0.0.1`, and `Client.Mounts` bind-mounts files the test wrote,
such as a CA certificate (`OneShotContainer.Mounts`). The machine states in the
table below are handled as `Start` handles them; a run the docker client did
not finish (`interoplab.OneShotDidNotExit`), or an exit code `docker run` keeps
for its own failure (125 to 127), fails the test. The gNMI server tests run
gnmic this way (`internal/component/gnmi/gnmic_docker_test.go`, tag `docker`),
exercising both authentication modes over CA-verified TLS: in `auth-mode
secret` (`--token`), Capabilities, Get, Subscribe ONCE (`subscribe --mode
once`), and Set decoded from gnmic's protojson output, plus missing-secret and
wrong-secret requests refused `Unauthenticated`; and in `auth-mode user`
(`--username`/`--password`), `capabilities`, `get`, `subscribe --mode once`,
and `set` (asserting the committed value and `audit.ActionConfigCommit` actor),
plus a wrong-password request refused `Unauthenticated`.

`labtest` runs no Docker host kernel check: Ze runs in the test process on the
host, and that check guards a containerised Ze. A peer that needs a Ze-kernel
feature belongs in an `interoplab.Suite` lab. Only a `_test.go` file, or tooling
under `internal/le`, imports `labtest` (`./le arch tier check`,
`docs/architecture/module-tiers.md`).
<!-- source: internal/le/interoplab/labtest/labtest.go -- Start, start, host.prepare, digestPinned, host.release -->
<!-- source: internal/le/interoplab/labtest/container.go -- Container, host.build, host.readyInContainer -->
<!-- source: test/interop-container/hello/main.go -- main, waitForShutdown -->
<!-- source: test/interop-container/Dockerfile.registry -- pinned CNCF Distribution v3.1.4 peer -->
<!-- test: internal/plugins/container/registry/interop_docker_test.go TestRegistryInteropDistribution, TestRegistryInteropRedis -->
<!-- source: internal/plugins/flowexport/collectors_docker_test.go -- TestFlowExportNFDumpInterop, TestFlowExportSFlowToolInterop, TestFlowExportSFlowToolSamplePoolInterop -->
<!-- source: internal/le/interoplab/labtest/labtest.go -- Run, run, Client -->
<!-- source: internal/le/interoplab/docker.go -- OneShotContainer, OneShotDidNotExit -->
<!-- source: internal/component/gnmi/gnmic_docker_test.go -- TestGnmicInterop -->
<!-- source: internal/plugins/ntp/ntp_chrony_docker_test.go -- TestNTPClientSyncsFromChrony, TestNTPClientRejectsUnsynchronisedChrony -->
<!-- source: internal/le/interoplab/container.go -- DetachedContainer.PublishedPorts, ContainerPort, Docker.PublishedPort -->

### Debugging Failures

The shared orchestrator does not read container logs. Each suite's checker adds
them to the failure it returns:

| Suite | What a failed checker carries |
|-------|-------------------------------|
| BGP (`interop`) | the last 80 log lines of each peer the scenario started (`checkerFailure`, `internal/le/interoplab/bgp/check_engine.go`), pmacct's message log, and for `speaker` and `speaker2` a section headed `extended relay files`: the relay's `-result.json` verdict and the last 8 rows of its `-ze.jsonl` and `-frr.jsonl` captures under the `extendedCaptureBase` prefix, each row cut to 512 characters and the section to its last 8192 octets. A file that does not exist is printed `missing`, and a prefix with none of the three files says so in one line. The section is read even when the speaker logged nothing (`extendedRelayDump`, `internal/le/interoplab/bgp/extended_relay.go`) |
| IPsec (`interop-ipsec`) | the last 60 log lines of Ze, strongSwan, the NAT box and FRR, for each one the scenario started, read after the checker's own deadline has passed, all of them within one 20 s bound (`checkerFailure`, `internal/le/interoplab/ipsec/failure.go`) |
| RSVP-TE (`interop-rsvpte`) | each peer's capture tail and the last 60 log lines (`diagnosticError`, `internal/le/interoplab/rsvpte/checkers.go`) |
| A package test's own server (`labtest.Start`) | the last `Spec.LogLines` lines (1 to 1000) of its container, written to the test log by `t.Cleanup` when the test failed, before the container is removed (`host.release`, `internal/le/interoplab/labtest/labtest.go`) |

A `docker exec` that runs past its 30 s bound names the container, the command it
ran there (cut at its first line and at 160 bytes), and the bound
(`execOperation`, `internal/le/interoplab/docker.go`).
<!-- source: internal/le/interoplab/ipsec/failure.go -- checkerFailure, checkerFailureReport -->
<!-- source: internal/le/interoplab/docker.go -- execOperation, commandError -->

For more detail:

- `VERBOSE=1` enables debug output (polling status, container commands, raw CLI output)
- `SESSION_TIMEOUT=120` increases the session establishment timeout (default 90s)
- Single-scenario runs isolate the problem: `INTEROP_SCENARIO=bgp-graceful-restart-frr ./le test integration interop`

### Writing a New Scenario

1. Create a descriptively named directory under `test/interop/scenarios/`.
2. Add `ze.conf` and whichever peer configs the scenario needs.
3. Add the scenario's ordered assertions to `scenarioOperations` and
   `scenarioExtras`, or register a bespoke checker in `specialCheckers` when the
   control flow is non-linear.
4. For a bespoke checker, put each decision in a pure predicate in
   `check_rfc_predicate.go` and add its both-polarity subtest to
   `TestBespokeCheckerBranches`.
5. Run `INTEROP_SCENARIO=<name> ./le test integration interop`.

`TestCheckerPopulationMatchesProducer` compares every scenario directory with
the package-local registry. `TestEveryCheckerFailsClosedWithoutPeerEvidence`
rejects a checker that can pass without reading a peer. Each negative assertion
must carry positive proof that its query mechanism ran.
<!-- source: internal/le/interoplab/bgp/checkers.go -- checkers -->

#### A scenario that reads the RIB loads `bgp-rib` and keeps its bus filter open

`bus { endpoint rib { internal bgp-rib; } }` loads `bgp-rib`, and by its
registered participant defaults `bgp-rib` receives `bgp:update`, `bgp:state`,
and `bgp:refresh` from every peer (`Server.PeerScopedProcs`,
`internal/component/plugin/busgraph/delivery_graph.go`) with nothing extra written
on the peers. If a scenario needs to narrow which peers feed the RIB, it writes
a `bus` override on the endpoint or peer, for example:

```ze
bus {
    endpoint rib {
        internal bgp-rib;
        receive {
            from [ /bgp/peer/edge1 ];
        }
    }
}
bgp {
    router-id 192.0.2.1;
    peer edge1 {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session { asn { local 65000; remote 65001; } }
    }
}
```

If an override cuts `bgp-rib` off from every peer, `"peers": 0` from
`show rib bgp | status` while `show bgp peer` reports sessions Established
is the tell, and `show config running | implied` shows what the written filter
replaced.

#### Explicit configuration is authoritative at every start

`ze start <file>` reads that file on every start, including a container restart.
Persisted configuration from a previous run does not replace the explicit input.
The labs mount individual configuration files, so replacing a source file by
rename can leave an existing container's bind mount on the old inode. Recreating
the container refreshes the mount; the harness creates each container once.

For Ze's configuration syntax, see [docs/architecture/config/syntax.md](https://github.com/ze-software/ze/blob/main/docs/architecture/config/syntax.md).
Copy an existing scenario's `ze.conf` as a starting point.

## ExaBGP Wire Compatibility (`test/exabgp-compat/`)

A separate test suite validates that Ze's wire encoding matches the reviewed
ExaBGP API 6.0.0 contract fixtures. The compiled Go server negotiates each BGP
session and compares every received frame byte-for-byte.

### What It Tests

The harness migrates each ExaBGP-derived configuration, runs Ze, and compares
its wire bytes with the known-good fixture. The 42 `.ci` cases in
`test/exabgp-compat/encoding/` use `option=file:`, `option=serial`, `1:cmd:`,
`1:raw:`, `1:signal:`, and `1:json:` records rather than the standard `.ci`
format. `option=serial` marks process-driven fixtures that must not overlap
other ExaBGP harness instances; the runner executes those after the parallel
batch.

The mock replies with the client's OPEN capabilities, changing only its AS
number and router ID; it does not infer capabilities from expected UPDATEs.
Migration expands an omitted or empty ExaBGP family block to every family
registered in the current binary. An explicit family block stays restricted
to its entries. `conf-vpn` explicitly declares `ipv4 mpls-vpn`, which migrates
to `session > family ipv4/mpls-vpn`, so both OPENs advertise AFI 1, SAFI 128.
The negotiated-family guard remains active: RFC 4760 Section 8 requires both
speakers to advertise the family for bidirectional exchange.

`<prefix>:signal:<NAME>` marks the point in a connection's script where the
runner reloads Ze. It divides the script into groups. Each earlier release
frame must match before the reload. A Ze wire allowance can also discharge its
declared step with an exact substitute or an observed omission. The mock fails
a frame that arrives before its group. It checks later groups after the reload. Each signal step consumes the NEXT `option=file:` config the case
names, so a case owes one config more than it has signals, and the runner
refuses a case where those two counts disagree. `test/exabgp-compat/api/api-reload.ci`
is the case that drives this: its withdrawal of `2.0.0.0/24` is produced BY the
reload.

The historical 4.2 `api-flow` helper restarts, so its Ze case selects
`option=allowed-wire-window:ordered-prefix interleave 1,3`. The comparison
ends at the first restoration of A after its announcement and withdrawal.
End-of-RIB and B (effective positives 1 and 3) must each have arrived
exactly once by then. A missing item at restoration fails immediately. The
historical helper sleeps before sending its commands and does not wait for
End-of-RIB. A live run received B
before A. A pipe read can also dispatch A’s withdrawal before B if A was
installed by an earlier read. Check each UPDATE through the restoring A. Release proof uses all seven original records under
the original group rules. The acknowledged-command companion retains the
full silence interval after its final reannouncement. The case's
`option=env:exabgp_api_version=4` applies during migration of each config
and when the daemon starts.

An EOR or B still missing at restored A fails the historical comparison,
even if the peer subsequently receives the frame in a conforming exchange.
The failure establishes which evidence was missing at the cutoff. To identify
a producer defect, correlate helper reads and restarts with accepted commands,
selected-writer receipts and wire bytes on this connection. The pinned release
and the acknowledged full-window case provide separate controls.

The fixtures name ExaBGP's reload signal, `SIGUSR1`. Ze reloads on SIGHUP, so
the runner translates the name (`deliverExaBGPReloads`), writes the next
migrated config over the path Ze reads, and signals Ze's own pid rather than the
process group, which also holds the bridge's scripts.

Coverage includes:

| Category | Examples |
|----------|----------|
| Address families | IPv4/IPv6 unicast, VPN, FlowSpec, FlowSpec VPN, EVPN, VPLS, MPLS labeled, MUP, MVPN |
| Path attributes | ORIGIN, AS_PATH, NEXT_HOP, MED, LOCAL_PREF, communities (standard, extended, large), AGGREGATOR, ORIGINATOR_ID, PREFIX_SID, SRv6 |
| Capabilities | 4-byte ASN, ADD-PATH, link-local next-hop, software version, hostname |
| Edge cases | Generic/unknown attributes, self-referencing routes, group limits, IPv4+IPv6 mixed configs, deferred announcement (watchdog) |

### Running

```bash
./le test functional exabgp
```

ExaBGP compatibility is part of the offline precommit gate.
<!-- source: test/exabgp-compat/encoding/ -- .ci test files for wire compatibility -->

## Test Hierarchy

| Workflow | Includes Interop? | Includes ExaBGP? | Requires Docker? |
|----------|-------------------|-------------------|-------------------|
| Offline precommit gate | No | Yes | No |
| Standard functional sweep | No | Yes | No |
| `./le test integration interop` | Yes | No | Yes |
| `./le test functional exabgp` | No | Yes | No |

Interop tests are intentionally separate from the pre-commit gate because they require
Docker and take longer to run. ExaBGP wire compatibility tests run as part of the
standard verification suite.

## Current Scope

Interop scenarios cover core BGP: session establishment, route exchange, withdrawal,
capabilities (4-byte ASN, ADD-PATH, GR, route refresh, PATHS-LIMIT), communities, MD5
auth, route server behavior, route reflection, policy import/export, RPKI origin
validation, BMP monitoring, BFD failover, ECMP, SRv6 VPNv6, remove-private-as export
policy, GTSM, AS112, and non-unicast address families (EVPN, VPN, FlowSpec). The suite
also includes full IS-IS and OSPFv2/OSPFv3 interop families (adjacency, flooding, SPF,
dual-stack, authentication, TE, LFA/TI-LFA, graceful restart, and segment routing).
ExaBGP compat covers wire encoding for all supported address families.
<!-- source: test/interop/scenarios/ -- scenario directories -->

## Known Vendor Limitations

| Vendor | Limitation | Affected Scenario | Workaround |
|--------|-----------|-------------------|------------|
| BIRD (rejection observed at 2.15; at 3.4.1 `bgp-ipv6-ebgp-bird` passes with the workaround, and the rejection without it was not rerun) | Enforces next-hop reachability for IPv6 routes. On IPv4-only Docker networks, IPv6 next-hops are unreachable and BIRD rejects routes as invalid (RFC 7606 treat-as-withdraw). | bgp-ipv6-ebgp-bird | Add `multihop;` to BIRD config to disable the directly-connected next-hop check. |
| FRR (observed at 10.3.1; not separately re-asserted at 10.7.1) | Enforces the 7-octet Label-Index TLV length check on every family including IPv4 VPN and resets the session with NOTIFICATION 3/5 (Attribute Length Error) on a 6-octet Label-Index TLV, whereas RFC 8669 Section 3.1 requires ignoring Label-Index off labeled unicast (`RFC8669-3.1-2`). | bgp-prefix-sid-malformed-frr | Keep Ze RFC 8669 Section 3.1 compliant (never imitate FRR's reset); use a valid SRv6 L3 Service TLV without Label-Index as the VPN control frame (c) in `bgp-prefix-sid-malformed-frr` and prove the ignored-off-LU case in `test/plugin/prefixsid-malformed-receive.ci`. |

<!-- source: test/interop/scenarios/bgp-ipv6-ebgp-bird -- BIRD next-hop reachability -->

## Related Documents

- [`.ci` test format](../ci-format/index.md) -- Ze's standard functional test file format
- [Functional test system](https://github.com/ze-software/ze/blob/main/docs/functional-tests.md) -- complete guide to the functional test system
- [BGP implementation comparison](https://github.com/ze-software/ze/blob/main/docs/comparison.md) -- feature matrix comparing Ze with FRR, BIRD, GoBGP, ExaBGP, and others
- [ExaBGP comparison report](https://github.com/ze-software/ze/blob/main/docs/exabgp/exabgp-comparison-report.md) -- detailed implementation differences between Ze and ExaBGP
