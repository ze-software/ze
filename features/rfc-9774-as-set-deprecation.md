# RFC 9774 AS_SET and AS_CONFED_SET deprecation

## Meta

| Field | Value |
|-------|-------|
| Name | RFC 9774 AS_SET and AS_CONFED_SET deprecation |
| Kind | protocol |
| Subsystem | bgp |
| Scope | complete |
| Level | experimental |
| Components | internal/component/bgp/message, internal/component/bgp/reactor, internal/component/bgp/plugins/rib |
| Real-path tests | test/plugin/rfc9774-as-set-receive-treat-as-withdraw.ci, test/encode/rfc9774-as-set-not-advertised.ci, test/plugin/rfc9774-as-set-api-not-advertised.ci |
| Interop | bgp/bgp-rfc9774-as-set-frr |
| RFCs | rfc9774 |
| Docs | docs/features/bgp-protocol.md |
| Doc review | 2026-12-31: read the changes to the RFC 9774 and aggregate code since 2026-12-28 and the changed AS_SET row of the protocol page. A planned restart now keeps an aggregate discard route until routes are selected again, which contradicts nothing here. |
| Defect review | 2026-10-19: the one defect met (static UPDATE grouping key omitting raw attributes) is fixed in f3cb2fe96f, journal row key-omits-a-fact-the-builder-uses marked fixed; no plan/immediate spec names RFC 9774 |

## Description

Ze withdraws routes containing an AS_SET or AS_CONFED_SET on normal send paths, and by default withdraws them on receipt. A received UPDATE whose AS_PATH or AS4_PATH holds either segment type is treat-as-withdraw (RFC 7606), whatever the AS width, so the route is never installed and a route the peer announced earlier is withdrawn. The one exception is a peer whose `session as-set` the operator set to `accept` (the default is `withdraw`), the operator configuration RFC 9774 Section 3 allows; `ze exabgp migrate` writes it for an ExaBGP neighbor configured `as-set accept`. <!-- source: internal/component/bgp/reactor/config_as_set.go -- applyASSetPolicy --> <!-- source: internal/component/bgp/message/rfc9774.go -- ASPathSetSegment --> <!-- source: internal/component/bgp/message/rfc7606.go -- validateASPathAttr, validateASPathPolicy --> <!-- source: internal/component/bgp/message/rfc7607.go -- validateAS4PathAttr --> On send, every UPDATE a producer hands the session (relay, API, configured static route, plugin) is checked in the one writer: when any AS_PATH or AS4_PATH occurrence holds a set, the UPDATE is written as the withdrawal of its prefixes instead, logged as a rate-limited warning naming the peer and the route count, and counted on `ze_bgp_as_set_withdrawn_total`. Two sources are exempt from that check: the `send bgp <peer> raw` test instrument, which writes operator bytes as given, and a route that a `ze exabgp plugin` process originates, once the daemon has verified that process. <!-- source: internal/component/bgp/reactor/session_rfc9774.go -- transmittedPathHoldsSet, writeUpdateAsWithdrawal --> <!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody, writeUpdateBodyWithOptions --> A route aggregate (`bgp aggregate <prefix>`) carries no AS_SET either, and its origin AS does not change with its contributors, the consistent brief aggregation RFC 9774 Section 5.2 asks for. By default the origin is the local AS and the AS_PATH holds none of the contributors' ASes. `brief-origin-as <asn>` names another origin, and the AS_PATH is then the contributors' common leading AS_SEQUENCE cut after the right-most instance of that AS. A configuration with no local AS and no `brief-origin-as` is refused. <!-- source: internal/component/bgp/plugins/rib/aggregate.go -- aggregateOriginAS, aggregateBriefASPath, refuseUnformableAggregate --> The aggregate is not announced to an AS that contributed to it (Section 6.2). On this router it is a discard route while it is the selected route, so a packet it covers and no more specific route covers is dropped (Section 6.3). <!-- source: internal/component/bgp/plugins/rib/aggregate_peers.go -- aggregateContributingASes, aggregateWithheldFrom --> <!-- source: internal/component/bgp/plugins/rib/aggregate.go -- aggregateDiscardPath, publishAggregateRoute -->
