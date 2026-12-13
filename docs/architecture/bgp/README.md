# BGP Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for BGP forwarding, filters, origination, event capture, and plugin coordination.

| Document | Summary |
|----------|---------|
| [as112-coordination.md](as112-coordination.md) | Layering between AS112 health signals and BGP watchdog groups |
| [egress-attribute-rules.md](egress-attribute-rules.md) | RFC 4271 provenance and final wire admission rules for relayed UPDATEs |
| [fanout-dedup.md](fanout-dedup.md) | Sharing the forwarding plan across destinations to avoid per-peer rework |
| [filter-irr.md](filter-irr.md) | `bgp-filter-irr` plugin applying IRR AS-SET prefix lists in the filter chain |
| [filter-path-asn.md](filter-path-asn.md) | `reject-asn` filter plugin stopping transit leaks without dropping the session |
| [healthcheck-plugin.md](healthcheck-plugin.md) | Healthcheck plugin monitoring services and driving BGP watchdog announcements |
| [interface-event-reactions.md](interface-event-reactions.md) | BGP reactor reactions to kernel interface address changes |
| [on-demand-origination.md](on-demand-origination.md) | Tracked on-demand CLI route origination and withdrawal by reference |
| [peeringdb-prefix-update.md](peeringdb-prefix-update.md) | PeeringDB max-prefix refresh through the editor with `update bgp peer` |
| [protocol-event-capture.md](protocol-event-capture.md) | Capturing and replaying BGP session events through the state machine |
| [replay-cursor.md](replay-cursor.md) | Batching Adj-RIB-Out replay from the RIB plugin to the engine |
| [structural-forwarding.md](structural-forwarding.md) | Structural changes that moved work off the route-server forwarding path |
