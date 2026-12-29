# Security

## Security

<!-- comparison:security -->

<!-- source: internal/core/network/md5_linux.go -- setTCPMD5Sig -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container md5, container ttl -->
<!-- source: internal/component/bgp/plugins/rpki/rtr_pdu.go -- parsePrefixPDU, parseASPAPDU -->
<!-- source: internal/component/bgp/plugins/filter_remove_private_as/filter_remove_private_as.go -- evaluateRemovePrivateAS -->
<!-- source: internal/core/privilege/drop_linux.go -- Drop, switchCredentials -->

At the reviewed revision, Ze enforces TCP MD5 for explicitly addressed peers.
A [dynamic group password](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bgp-peering.md#L223-L241) does not enforce MD5 on the listener.
The initial SYN-ACK can also use the default TTL before the group settings apply.
<!-- source: internal/component/bgp/reactor/listener.go -- Listener.md5Peers -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- buildDynamicPeerSettings -->
<!-- source: docs/guide/bgp-peering.md -- dynamic groups, TCP MD5 and GTSM -->

[BIRD 2][bird2] and [BIRD 3][bird3] support TCP-AO on supported systems and
exclude dynamic BGP sessions. [GoBGP](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L3835-L3899) and [ExaBGP](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/src/exabgp/reactor/network/tcp.py#L290-L299) also implement TCP-AO on Linux with kernel support. [rustbgpd][tour] documents Linux keyrings.
[freeRtr's tests][free] exercise policy based on ASPA validity. Its source checks
the provider steps of the path in both directions. Since December 2026 the check also uses
the BGP role of the peer. The source names no draft revision. The [FRR 10.7.1 RPKI module](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_rpki.c#L893-L899) checks route origins. The [rolling manual](https://docs.frrouting.org/en/latest/bgp.html#aspa-as-path-verification) documents ASPA with a compatible RTR library.
