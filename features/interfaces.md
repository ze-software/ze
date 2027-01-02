# Interfaces

## Meta

| Field | Value |
|-------|-------|
| Name | Interfaces |
| Page | docs/features/interfaces.md |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | complete |
| Level | experimental |
| Components | internal/component/iface, internal/plugins/iface, internal/plugins/cos, internal/core/rtproto/rtproto.go |
| Real-path tests | test/plugin/iface-tunnel-kinds.ci, test/plugin/iface-vlan-qos.ci, test/plugin/iface-cli-ops.ci, test/plugin/iface-verbs.ci, test/plugin/iface-rate-json.ci, test/plugin/iface-ensure-rollback.ci, test/plugin/iface-learned-route-metric.ci, test/plugin/iface-route-protocol-name.ci, test/plugin/iface-bond-member-refused.ci, test/plugin/iface-bond-lacp-apply.ci, test/plugin/iface-bond-member-mtu-mac.ci, test/plugin/iface-bond-min-links-partner-refused.ci, test/plugin/iface-bond-member-move.ci, test/plugin/iface-bond-reload.ci, test/plugin/iface-bond-composition.ci, test/parse/iface-monitor-refused.ci, test/parse/iface-rpf-check.ci, test/parse/iface-netlink-accepts-wireguard.ci, test/parse/pppoe-client-keepalive.ci, test/parse/pppoe-client-ipv6.ci, test/parse/pppoe-client-ipv6-requires-enabled.ci, test/parse/iface-delegated-prefix-unknown-source.ci, test/parse/iface-delegated-prefix-subnet-id-invalid.ci, test/reload/tx-iface-apply.ci, test/reload/iface-delete-parent-vlans.ci, test/reload/iface-bridge-member-release.ci |
| Interop | bgp/dhcpv6-client-renew-kea, bgp/dhcpv6-client-confirm-kea, pppoe/01-pppoe-chap-ipv4, pppoe/pppoe-ipcp-dns-rejected-ze-client, pppoe/pppoe-ipv6cp-ze-client, pppoe/pppoe-ipv6cp-rejected-ze-client, topology/pppoe-dhcpv6-pd-ze-client, topology/road-warrior |
| Docs | docs/features/interfaces.md, docs/guide/pppoe.md |
| Doc review | 2026-12-31: corrected the VPP `cross-connect` limits against `verifyCrossConnectVPP` and the IPv6 `rpf-check` backend against `ze-iface-conf.yang`; the bond, rate gauge and route priority claims match the code. Earlier, 2026-12-28: The Linux test `test/reload/iface-delete-parent-vlans.ci` confirms the VLAN units and deletion described in `docs/features/interfaces.md` against `applyIfaceOperation` and `netlinkBackend.DeleteInterface`. The unit names in `docs/guide/pppoe.md` still match `unitOSName`. Earlier, 2026-12-28: verified VPP `cross-connect` VLAN units (dedicated per-VLAN `pipe` pairs, `qos-map` still refused), standalone VPP `bridge` domains (`list bridge` widened to `kernel vpp`, `BridgeDomainDump` via `reconstructBridgeDomains`, BVI loopbacks, `stp true` and same-cross-connect loops refused), and unbridged `cross-connect` BVI-promoted LCP TAP mirroring (`EnsureHostSide`) in `docs/features/interfaces.md` (`docs/guide/pppoe.md` checked, unchanged and accurate) against `internal/component/iface/cross_connect_vpp.go`, `internal/plugins/iface/vpp/{pipe,bridge,host_side}.go`, and `internal/component/iface/yang/ze-iface-conf.yang`. Earlier, 2026-12-27: verified VPP network-instance, `pipe` cross-connect, tunnel/WireGuard underlay table separation, `fwmark` refusal, and `BridgeSetSTP` skip additions across `docs/features/interfaces.md` and `docs/architecture/iface/management.md` against `placeTableInstances` (`internal/component/iface/instance_place.go`), `reconcileMirroredVRFs` / `enslaveMirroredHostSide` (`internal/component/iface/host_side_apply.go`), `verifyCrossConnectVPP` / `verifyBridgeSTPVPP` (`internal/component/iface/cross_connect_vpp.go`), `applyConfigPass` (`internal/component/iface/config_apply.go`), `vppBackendImpl` VRF/`pipe`/FIB/tunnel/WireGuard code (`internal/plugins/iface/vpp/vrf.go`, `pipe.go`, `fib_instance.go`, `tunnel.go`, `vxlan.go`, `wireguard.go`, `verify_wireguard.go`), and `ze-iface-conf.yang`. Earlier, 2026-12-27: the additions to `docs/features/interfaces.md` for VPP IPv6 DAD and DHCPv6 (`dadTracker`, `startDAD`, `handleDADEvent`, `runDuplicateRemoval` in `internal/plugins/iface/vpp/dad.go`, `startMonitor`/`stop` in `internal/plugins/iface/vpp/monitor.go`, `fillAddresses` in `internal/plugins/iface/vpp/query.go`, `AddAddress`/`ReplaceAddressWithLifetime`/`RemoveAddress` in `internal/plugins/iface/vpp/ifacevpp.go`, `v6Worker.openOnce` in `internal/plugins/iface/dhcp/dhcp_v6_linux.go`, `reconcileOnRegistryChange`/`reconcileOnReadyWithJournal` in `internal/component/iface/config_apply.go`, and `container dhcpv6` parent-gate inheritance in `internal/component/iface/yang/ze-iface-conf.yang`) match their producing code (`b4da1cec22`, `93dc1db48f`, `458c4b9cd1`) and are proven live on VPP v26.06 by `TestVPPDHCPv6DADDeployment` (PASS, 61.4s), `TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique`, and `test/parse/iface-vpp-accepts-dhcpv6.ci`. `docs/guide/pppoe.md` was checked against the change and remains accurate and uncontradicted. Earlier, 2026-12-27: the additions to `docs/features/interfaces.md` for VPP MAC-change capability verification (`iface.MACChangeVerifier` in `internal/component/iface/backend.go`, `ifaceConfig.verifyMACChanges` in `internal/component/iface/mac_verify.go`, `vppBackendImpl.VerifyMACChange` and `macChangeRefusal` in `internal/plugins/iface/vpp/mac_capability.go`, and `vppBackendImpl.SetMACAddress` in `internal/plugins/iface/vpp/query.go`) match their producing code and are proven on VPP v26.06 by `TestVPPMACChangeCapabilityDeployment` at `33a3429089` (PASS, 5.78s). `docs/guide/pppoe.md` was checked against the change and remains accurate and uncontradicted. Earlier, 2026-12-26: the additions to `docs/features/interfaces.md` for VPP `sw_if_index` identity verification (`resolveVerified`/`resolveVerifiedLocked` and `ErrStaleInterfaceIndex` unmasked by `takenAway` in `internal/component/iface/already_gone.go`), monitor reused-index protection (`handleEvent`, `consumeReleased`/`removeReported`, `evictStaleAtLiveIndex`), unconditional rollback LCP pair restoration (`wholeDevices.remake`, `remakeHostSide`, `finishRemadeHostSides`), and create-time MPLS/uRPF scrubbing (`clearNewInputFeaturesLocked`) match their producing code and are proven on VPP v26.06 (`./le test deployment vpp-iface` 20/20 OK plus live `vat2`+`vppctl` probe at `a73ca3a383`). `docs/guide/pppoe.md` was checked against the change and remains accurate and uncontradicted. Earlier, 2026-12-25: the additions to `docs/features/interfaces.md` for VPP Linux devices (`### VPP (opt-in, via GoVPP)` table), the VPP `autoconf`/`accept-ra` guard (`hostSideSettings.write`, `writeHostSideLeaf` in `internal/component/iface/host_side_settings.go`), WireGuard `source-address` on VPP (`### Source address on VPP`, `ze-iface-vpp-conf.yang` augment, `verifyWireguardSourceTree` in `internal/plugins/iface/vpp/verify_wireguard_source.go`, `ensureWireguardInterface` in `internal/plugins/iface/vpp/wireguard.go`), WireGuard peer routes on VPP (`### Routes to the peers on VPP`, `wireguardRoutesWanted`/`settleWireguardRoutes`/`adoptWireguardRoutes` in `internal/plugins/iface/vpp/wireguard_routes.go`), and VPP bond mode hashing (`mapVPPBondModeAndLB` in `internal/plugins/iface/vpp/bond.go`) match their producing code and are proven on VPP v26.06 by `./le test deployment vpp-iface` (19/19 pass at `75159bd33a`). `docs/guide/pppoe.md` remains accurate and uncontradicted. Earlier, 2026-12-24: the paragraphs of docs/features/interfaces.md on a VPP that does not answer (a commit that fails at the first missing answer, its undo, the earlier config that stays owed, and the budgets) match commitStep, missingAnswerError, oweUndo, endOwedUndo, settleOwedUndo, afterOwedUndo and commitBudgets in internal/component/iface/commit_step.go and applyConfig and payOwedApply in config_apply.go. docs/guide/pppoe.md makes no claim about a VPP that does not answer. They contradict nothing in this declaration. Earlier, 2026-12-21: added the bond/LACP paragraph in Description and all seven `test/plugin/iface-bond-*.ci` files in Real-path tests. Added the `Bonding / LACP` rows and `### Bond interface management` section in docs/features/interfaces.md. Verified leaves, defaults, ranges, backend gates, doctor codes, and gauges against the iface YANG schema and Go sources. Kernel bond/LACP runtime behavior is proven in QEMU on `7.3.0-ze` (`CONFIG_BONDING=y`) via `bond_integration_linux_test.go` and the six QEMU `.ci` tests. VPP bond/LACP (`backend vpp`, `ze_vpp` post-release) is implemented and proven against real VPP v26.06 via `TestVPPBondLACPDeployment`. Earlier, 2026-11-28: the sentence of docs/features/interfaces.md that said to use the VPP backend when VPP owns the dataplane now says VPP is planned after the first release and to use kernel for production, and docs/guide/pppoe.md gained the same release sentence in its provider paragraph; both state release timing and contradict nothing in this declaration. Earlier, 2026-11-23: the paragraph added to docs/guide/pppoe.md (subscribers on the VPP provider are not rate limited: the VPP traffic backend refuses the shaper's upload policer, and a CoA rate change is answered with a CoA-NAK) adds to, and contradicts nothing in, this declaration, whose Mikrotik-Rate-Limit clause names rate extraction only. Earlier, 2026-11-09: the RA RDNSS dns-source paragraph and its table in docs/features/interfaces.md match raSelectRDNSS, receivedEnd, raSelfAddress, raOnLink, raOffLink, raUnitDevice and logRDNSSSelection in internal/component/iface/ra_dns_source.go (radius refused there) and advertiser.update, advertiser.build, advertiser.sent and advertiser.rdnssLifetime in internal/plugins/iface/ra/advertiser.go (rdnssWithdrawnPerRA 8 per advertisement, retiringRDNSSMax = ndp.MaxInitialAdvertisements 3 x 8 = 24 queued withdrawals); the docs/guide/pppoe.md paragraph on the subscriber's IPCP DNS matches poolDNSDefault (radius, configured, received, first-usable) in internal/component/l2tp/plugins/pool/dns_source.go; neither change touches the PPPoE client DNS or IPv6 paragraphs this declaration describes. Earlier, 2026-11-08: the PPPoE client IPv6 paragraph matches clientIPv6CP.receiveNak (adopts a valid suggested Interface-Identifier, a fresh one when it equals the last Nak Ze sent), receiveReject (a rejected Interface-Identifier stops IPv6CP with one WARN, IPCP stays), protocolRejected (an LCP Protocol-Reject naming IPv6CP stops it), connectedSession.applyIPv6CP (passes IPv6 on Opened, discards it on Closed, ze_pppoe_client_ipv6cp_opened), applyPPPoELinkLocal and applyPPPoEClientSysctls (link-local and net.ipv6.conf.<name>.* on the session device), reconcileDHCP (DHCPv6 on the pppoe-client device, DUID from the source interface) and verifyDelegatedPrefixes, requestsDelegation and deriveDelegatedAddress (the delegated-prefix use and its refusals); the three added interop scenarios exist under test/interop-pppoe/scenarios and test/interop-topology/scenarios, and the four added parse tests under test/parse. Earlier, 2026-11-08: the PPPoE client DNS paragraph matches ipcpInitialRequest (IP-Address, Primary and Secondary DNS at 0.0.0.0), adoptNakDNS (only a unicast Nak value is adopted), the Configure-Reject branch of negotiateIPCP (a Rejected DNS option is dropped, a Rejected IP-Address fails) and PPPoEClient.endSessionLeases; both named interop scenarios exist under test/interop-pppoe/scenarios; the docs/features/interfaces.md DNS row and the RA paragraph match Resolvers and wanResolver.holdsDefault (one WARN when a WAN starts failing, one INFO when it resolves). Earlier, 2026-11-07: the PPPoE client keepalive and reconnect paragraph matches the YANG leaves keepalive interval and failures and reconnect delay-min and delay-max (defaults 10, 3, 1 and 60) in internal/component/iface/yang/ze-iface-conf.yang, keepaliveLoop (ends the session when echoFails reaches the configured failures), pppoeClientConfigChanged (timing excluded from the restart comparison) and setTiming (stored for the next session and the next wait). Earlier, 2026-10-20: the DHCPv6 move paragraph of docs/features/interfaces.md matches confirmAfterMove, dropAddresses and v6ConfirmCollector (Confirm after the CNF_MAX_DELAY wait, Success or silence keeps the lease, NotOnLink alone removes every address and solicits); both Interop scenarios exist under test/interop/scenarios; the row itself says target-runner evidence is still required; anchors (rtproto Iface 253, route-priority default 254, tunnel ttl defaults) exist at the named files |
| Defect review | 2026-12-28: Linux tests confirm that a commit removes a dummy and both VLANs and that another commit releases removed bridge members. The last finding from the 2026-10-07 review is closed. `test/parse/iface-monitor-refused.ci` confirms that Ze rejects `interface monitor` in both configuration formats and accepts a loopback unit. |
| Extra criteria | supported: privileged netlink API evidence on a target runner per link type = none yet |

## Description

The PPPoE client answers access-network LCP renegotiation on the existing session.
Standalone tests cover repeated authentication, IPCP and complete result
notifications. The interface consumer reapplies changed MTU, local/peer addresses
and the default route; consumer tests cover reapplication and failure handling.
Target-kernel proof and wholesale interoperability proof remain outstanding.
<!-- source: internal/component/l2tp/pppoeclient/connected_session.go -- restart -->
<!-- source: internal/component/l2tp/pppoeclient/rfc1661_connected_changes_test.go -- TestConnectedChangesEveryCompletion, TestConnectedChangesNewestWins -->
<!-- source: internal/component/iface/pppoe_client.go -- runSession -->
<!-- source: internal/component/iface/pppoe_changes_test.go -->

The PPPoE client asks IPCP for the access network's DNS servers (RFC 1877
Primary and Secondary DNS), adopts the unicast values the access concentrator
Naks back, and keeps the session up when it Rejects them. The learned servers
become the session's resolver record, replaced when a renegotiation changes
them and withdrawn when the session ends, and `show interface pppoe-client`
reports them as `dns-servers`. The accel-ppp interop scenarios
`01-pppoe-chap-ipv4` and `pppoe-ipcp-dns-rejected-ze-client` prove both halves.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- ipcpInitialRequest, adoptNakDNS -->
<!-- source: internal/component/iface/pppoe_client.go -- PPPoEClient.endSessionLeases -->
<!-- source: internal/le/interoplab/pppoe/check_client.go -- checkZeClient -->
<!-- source: internal/component/iface/pppoe_change_lifecycle_test.go -->

The PPPoE client's dead-peer detection and redial hold-off are configurable on
each `pppoe-client` entry: `keepalive { interval; failures }` sets how often an
LCP Echo-Request is sent (1 to 3600 seconds, default 10) and how many unanswered
requests in a row end the session (1 to 255, default 3), and
`reconnect { delay-min; delay-max }` bounds the doubling wait before the next
discovery (1 to 3600 seconds, defaults 1 and 60). `delay-max` below `delay-min`
is refused naming both leaves. A reload that changes only these leaves keeps the
running session up: the new values apply from the next session and the next
redial wait.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- container keepalive, container reconnect -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->
<!-- source: internal/component/iface/pppoe_client.go -- pppoeClientConfigChanged, setTiming -->

The PPPoE client carries IPv6 when its `ipv6 enabled` is true: it negotiates
IPv6CP beside IPCP (RFC 5072), each Configure-Request carrying one
Interface-Identifier. A valid identifier the access concentrator Naks back is
adopted for the next request, and a fresh one is chosen when the suggestion
equals the one Ze last Naked (RFC 5072 Section 4.1). Once IPv6CP opens, the
session device passes IPv6 and holds the link-local address formed from the
negotiated identifier. An access concentrator that sends an LCP Protocol-Reject
for IPv6CP, Configure-Rejects the identifier, or never answers stops IPv6CP
only: IPCP and IPv4 stay up, and a rejected identifier is logged at WARN. The
`accept-ra`, `autoconf` and `forwarding` leaves become the
`net.ipv6.conf.<name>.*` sysctls of the session device each time a session
creates it, so the client can take its default route and a SLAAC address from
the access concentrator's Router Advertisements. A `dhcpv6` block runs the
DHCPv6 client on the session device, with its DUID-LL and IAIDs built from the
source interface unless `duid` is set, and `pd { length }` asks for a delegated
prefix. A LAN unit numbers from that prefix with `ipv6 delegated-prefix
<pppoe-client> { subnet-id; interface-identifier }`: it holds the /64 at
`subnet-id` with the remaining lifetimes of the delegation, and its Router
Advertisements follow the CE rules of the IPv6 Router Advertisements feature.
Config verify refuses a `subnet-id` the delegated length cannot hold, two units
taking one id from one source, and a source that is not a `pppoe-client` whose
`dhcpv6` asks for a prefix; the editor completes the source from that same set.
`ze_pppoe_client_ipv6cp_opened{name}` and `ze_iface_delegated_prefixes_held{name}`
report the state. The accel-ppp scenarios `pppoe-ipv6cp-ze-client` and
`pppoe-ipv6cp-rejected-ze-client` prove the negotiated link-local, the RA default
route and SLAAC, and an IPv4 session that survives a rejected IPv6CP; the
`pppoe-dhcpv6-pd-ze-client` topology scenario proves the delegation reaching a
LAN host. `docs/guide/pppoe.md`, "PPPoE client IPv6", is the operator guide.
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- receiveNak, receiveReject, protocolRejected, applyIPv6CP -->
<!-- source: internal/component/iface/pppoe_client_ipv6.go -- parsePPPoEClientIPv6, applyPPPoEClientSysctls, applyPPPoELinkLocal -->
<!-- source: internal/component/iface/register.go -- reconcileDHCP -->
<!-- source: internal/component/iface/delegated_prefix.go -- verifyDelegatedPrefixes, requestsDelegation, deriveDelegatedAddress, delegationSourceReference -->
<!-- source: internal/component/iface/delegated_consumer.go -- installDelegatedAddress -->

Link aggregation uses `interface bond <name>` with modes `802.3ad`,
`active-backup`, `balance-xor`, `broadcast`, and `balance-rr`. The Linux
kernel backend is implemented with raw rtnetlink readback and no `/proc` reads.
It includes config verification, Phase 2a unified release-before-enslave
ordering, and live, `ifdown`, and `noslaves` reload handling. It also registers
`doctor-iface-bond-degraded`, `doctor-bond-unavailable`, and
`doctor-bond-unknown`. Prometheus exports the state of each bond and
`ze_interface_members{about="bond"}`, its configured and its active members.

Unit tests and `test/plugin/iface-bond-member-refused.ci` cover verification,
rtnetlink decoding, Phase 2a ordering, reload classification, doctor warnings,
and gauges. Real-kernel QEMU tests on `7.3.0-ze` (`CONFIG_BONDING=y`) prove the
kernel path: `bond_integration_linux_test.go` plus
`test/plugin/iface-bond-lacp-apply.ci`,
`test/plugin/iface-bond-member-mtu-mac.ci`,
`test/plugin/iface-bond-min-links-partner-refused.ci`,
`test/plugin/iface-bond-member-move.ci`,
`test/plugin/iface-bond-reload.ci`, and
`test/plugin/iface-bond-composition.ci`. The VPP bond backend
(`backend vpp`, `ze_vpp`) is implemented with `vpp.plugins.lacp`,
`doctor-vpp-lacp`, LCP pairing on bonds, member role guards, and `OnDrain`
withdrawal on managed VPP stops. `TestVPPBondLACPDeployment` proves an `802.3ad`
bond against real VPP v26.06, and `TestVPPLinkFollowsTheCableDeployment` proves
against real VPP v26.06 that an `active-backup` bond and its VLAN keep
`admin up` while losing operational `up` (`interface/down`) when all bond members
go down, and recover (`interface/up`) when a member returns.
<!-- source: internal/component/iface/bond.go -- BondSpec, BondInfo, BondMemberInfo, parseBondEntry -->
<!-- source: internal/component/iface/config_bond_verify.go -- verifyBonds -->
<!-- source: internal/component/iface/config_bond_apply.go -- releaseRemovedAggregatorMembers, applyBondReload, enslaveBondMembers -->
<!-- source: internal/component/iface/doctor_bond.go -- bondDoctorCheck, checkBondInterfaces -->
<!-- source: internal/component/iface/metric_bond.go -- bondSubject, writeConfiguredMembers, writeBond -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember -->
<!-- source: internal/plugins/iface/netlink/bond_rtnetlink_linux.go -- bondUpdateRequest, bondInfoFromAttrs, bondSlaveInfoFromAttrs -->
<!-- source: internal/plugins/iface/netlink/kernelcap_linux.go -- bondInterfaceProbe -->
<!-- source: internal/plugins/iface/vpp/link_carrier_deployment_integration_linux_test.go -- TestVPPLinkFollowsTheCableDeployment -->

The VPP backend (`interface backend vpp`, `ze_vpp`) also implements named `network { instance }` tables (`ip_table_add_del` for IPv4 and IPv6, `sw_interface_set_table`, address-preserving live rebind, teardown ordering, and boot/reconnect reconciliation via `ip_table_dump` + `sw_interface_get_table`), table-scoped FIB readbacks (`default`/`254` mapped to `fib vpp table-id`, named instances to `1000..1999`), tunnel and WireGuard underlay table separation onto `fib vpp table-id` with `wireguard fwmark` refused as kernel-only (`ze:backend "kernel"`), conditional LCP Linux VRF mirroring and TAP enslavement when `vpp.lcp.enabled`, empty `vpp.lcp.netns`, and `fib kernel` hold, `BridgeSetSTP` skip on `BridgeSTPUnreported` (`stp true` refused), bridge domains with a BVI loopback, and untagged and per-VLAN `pipe` `cross-connect` pairs (`pipe_create`/`pipe_delete`/`pipe_dump`), which can join a `bridge` or, unbridged and with `vpp.lcp.enabled`, carry BGP and host listeners. Ze refuses QoS maps on their `vlan-id` units and a `bridge` that holds both ends of one pair.
<!-- source: internal/plugins/iface/vpp/vrf.go -- SetMainTableID, EnsureInstanceTable, DeleteInstanceTable, SetInterfaceTable -->
<!-- source: internal/plugins/iface/vpp/pipe.go -- CreateVeth, deletePipeLocked, dumpPipes -->
<!-- source: internal/plugins/iface/vpp/fib_instance.go -- resolveInstanceTables -->
<!-- source: internal/plugins/iface/vpp/verify_wireguard.go -- verifyWireguardFWMarkTree -->
<!-- source: internal/component/iface/cross_connect_vpp.go -- verifyCrossConnectVPP, verifyBridgeSTPVPP -->
<!-- source: internal/component/iface/host_side_apply.go -- reconcileMirroredVRFs, enslaveMirroredHostSide -->

Linux interface management via netlink: ethernet, dummy, veth, bridge, loopback, VLAN (with 802.1p ingress/egress QoS maps translating PCP to internal priority and back, and named class-of-service profiles via the cos plugin with interface-level inheritance and per-unit override/opt-out; dynamic per-subscriber CoS via RADIUS Filter-Id "cos:\<name\>" or vendor-specific attributes (Cisco-AVPair, Juniper ERX, Nokia, Huawei) applied on session-up with mid-session CoA changes and session-down revert; MikroTik Mikrotik-Rate-Limit VSA for shaper rate extraction <!-- source: internal/plugins/iface/netlink/manage_linux.go -- CreateVLAN QoS maps, UpdateVLANQoSMap --> <!-- source: internal/plugins/cos/config.go -- parseCoSSections, installCoSProfiles, parseProfiles --> <!-- source: internal/plugins/cos/handler.go -- dynamic CoS event handler --> <!-- source: internal/component/l2tp/plugins/authradius/extract_vsa.go -- vendor VSA CoS/rate extraction -->), 9 tunnel kinds (GRE, GRETAP, IP6GRE, IP6GRETAP, IPIP, SIT, IP6TNL, IPIP6, VXLAN with a 24-bit VNI over UDP 4789 per RFC 7348), each carrying an outer-header TTL of 64 when the config names none, so an encapsulated packet survives a multi-hop underlay; `ttl 0` still asks the kernel to inherit the inner packet's TTL, and the default reaches kernel-backed tunnels only, because the VPP tunnel calls carry no TTL field, so a commit that names a `ttl` on a vpp-backed tunnel is refused by path rather than accepted and dropped <!-- source: internal/component/iface/yang/ze-iface-conf.yang -- container encapsulation choice kind, ttl and hoplimit defaults --> <!-- source: internal/component/iface/tunnel.go -- tunnelSchema, applyDefaults --> <!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- vxlan link build -->, and WireGuard (declarative peers with `$9$`-encoded keys); DHCP (config-driven, routes, DNS, NTP discovery), NTP client (clock sync, RTC, time persistence, max-step safety cap), monitoring, migration, mirroring, per-interface offload and steering (GRO, GSO, SG, TSO, LRO, hw-tc-offload via kernel ethtool ioctl; RPS, RFS via sysfs; boolean three-state: true/false/absent), per-family reverse path filtering (`rpf-check strict\|loose\|disable` in ipv4/ipv6 containers, IPv4 through the `rp_filter` sysctl, plus uRPF on VPP; IPv6 through an nftables fib lookup, refused on VPP), per-interface rate tracking (1s sampler with `show interface rate`, `monitor interface rate`, web rate columns), Prometheus metrics for the traffic and the link of every configured interface, which stay and say `missing` while its card is not there. Local privileged integration covers first-apply non-adoption, reload deletion scoped to previously managed links, and rollback of created kernel links after partial apply failure; target-runner evidence is still required before production deployment claims. Every kernel route the interface layer installs (DHCP, RA, PPPoE, PPP) carries `rtm_protocol` 253, the `ze-iface` producer id, and a delete matches on that protocol, so one producer's expiry cannot remove an operator static route. A default route learned on a unit takes metric 254 by default (`route-priority`, range 0..4294966271), on an interface unit and on a `pppoe-client`. <!-- source: internal/core/rtproto/rtproto.go -- Iface Proto = 253, name ze-iface --> <!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf route-priority default 254 --> The NTP client is compile-out-able with `ze_ntp` (the `show system` NTP block reads it through the nil-safe registry seam) and the class-of-service profiles with `ze_cos`; the dynamic per-subscriber CoS handler additionally requires `ze_l2tp` (a BNG feature: no sessions, no dynamic CoS). <!-- source: feature-gates.txt -- ze_ntp, ze_cos --> <!-- source: internal/plugins/cos/handler_off.go -- ze_l2tp-off stub -->
