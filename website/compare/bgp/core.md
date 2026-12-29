# Core protocol

## Core Protocol

A Yes indicates the operation in the row. It does not certify every requirement
of the cited RFC. For example, [Ze's BGP record][ze] lists open requirements.

<!-- comparison:core -->

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container capability, leaf route-refresh, container update-delay, leaf-list local-options, container shutdown -->
<!-- source: internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang -- container long-lived -->
<!-- source: internal/component/bgp/plugins/role/yang/ze-role.yang -- container role -->

[FRR][frr] supports `bgp update-delay`, local roles and the Only to Customer
attribute. For local AS migration, check whether the intended neighbor is
internal or external. [bio-rd][bio] lists RFC 5549. We have not established
coverage of the later RFC 8950 requirements.

The shutdown row covers a human-readable message. Sending Cease alone does
not establish [RFC 9003](https://www.rfc-editor.org/rfc/rfc9003.html) message support.
The ASN notation row distinguishes the formats accepted on input from those
available for display.

Ze accepts asplain, asdot and asdot+ input. `bgp as-notation` chooses the output format.

**BFD strict mode in Ze** takes effect when both peers negotiate the capability.
[Ze waits][ze-bfd] for BFD Up or AdminDown before proceeding. If a peer omits
the capability, BGP can establish normally. [FRR 10.7.1][frr-bfd] documents
a local strict setting. FRR's list of capability codes does not include the draft capability, so the two peers do not negotiate it.
<!-- source: internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang -- leaf strict -->
<!-- source: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/fsm.go#L1279-L1299 -- OPEN capabilities -->
<!-- source: internal/core/bgp/asn/asn.go -- Parse, Text, the three RFC 5396 notations -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- bfdStrictHolds, applyBFDStrictNegotiation -->
