# OSPF extensions

## OSPF standards

<!-- comparison:ospf-extensions -->

<!-- source: internal/plugins/ospf/te_ted.go -- LookupLink -->
<!-- source: internal/plugins/ospf/gr_helper.go -- graceOnReceive -->
<!-- source: internal/plugins/ospf/opaque.go -- originateOpaqueLSAs -->
<!-- source: internal/plugins/ospf/ldp_sync.go -- effectiveP2PCost -->
<!-- source: internal/plugins/ospf/ext_prefix.go -- extPrefixOnOriginate -->
<!-- source: internal/plugins/ospf/ri.go -- riOriginate -->
<!-- source: internal/plugins/ospf/sr_install.go -- installRoutes -->
<!-- source: internal/plugins/ospf/spf/lfa.go -- selectLFA -->

RFC 8666 carries segment identifiers in the Extended LSAs defined in RFC 8362.
[FRR 10.7.1](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_lsa.c#L175-L201) sends these types to the unknown LSA handler.
[BIRD 2.20.1](https://bird.nic.cz/download/bird-2.20.1.tar.gz) and [3.4.1](https://bird.nic.cz/download/bird-3.4.1.tar.gz) accept them without decoding the segment identifiers.
BIRD defines no Extended LSA type and originates none. We could not establish origination in FRR. Ze originates three types.
Its SPF calculation does not use received Extended LSAs. [Holo](https://github.com/holo-routing/holo/blob/v0.9.0/README.md) lists RFC 8362 and
RFC 8666 as supported and has a setting for them. freeRtr sends the same three types as Ze and reads
the two prefix types, but gives the segment identifiers the OSPFv2 type numbers instead of those in RFC 8666.

**A note on RFC 8362, because the row above says less than it looks.**
Ze's Extended LSAs carry the U-bit and the scope bits RFC 8362 Section 2 assigns,
0xA021 through 0xA029, with E-AS-External at AS scope (0xC025) and E-Link at
link-local scope (0x8028). RFC 8362 Section 2 wants the U-bit set "so that the
LSAs will be flooded by OSPFv3 routers that do not understand them", and that is
what Ze now sends. Until 2026-09-17 Ze declared those types less 0x8000, so RFC
5340 Section 4.4.1 held every one of them to the link and Ze's Prefix-SIDs
stopped at the first router in a mixed area that did not support them.

Ze originates 3 of the 7 Extended LSA types: E-Router, E-Intra-Area-Prefix and
E-Inter-Area-Prefix, the three OSPFv3 Segment Routing rides on.
<!-- source: internal/plugins/ospf/sr_origination_v6.go -- v6OriginateSR, v6BuildERouterBody, v6EIntraAreaPrefixBody -->
<!-- source: internal/plugins/ospf/sr_interarea_v6.go -- v6EInterAreaPrefixBody -->
