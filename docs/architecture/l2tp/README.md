# L2TP and Subscriber Access Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for L2TPv2, PPPoE, RADIUS subscriber profiles, quality observation, and the unified subscriber session model.
<!-- source: internal/component/l2tp/yang -- the L2TP configuration and API schema modules -->

## Reload and the listeners

L2TP binds its listeners only when ze starts. A reload therefore does not try a
listener address: it accepts the change, logs a warning with the restart
command, and the next start decides. This holds for a running L2TP and for one
that refused to start. `ze doctor` reports an address that did not bind.

The `l2tp` row of `show health` exists while L2TP is configured: an `l2tp` block
or a listener, and no `l2tp enabled false`. Beside a `pppoe` block, an `l2tp`
block with no listener counts only when it holds a `relay` or `relay-realm`
entry: otherwise it holds the authentication and the address pool that PPPoE
shares, and asks for no L2TP. The row also exists while the service
runs. So a reload that adds L2TP shows the row as degraded until ze restarts,
and one that removes L2TP keeps the row until then.
<!-- source: internal/component/l2tp/health_applies.go -- healthApplies, l2tpConfigured -->

PPPoE differs: its reload starts, changes and stops discovery, so a reload that
PPPoE cannot serve is refused. See [bng-5-pppoe.md](bng-5-pppoe.md).
<!-- source: internal/component/l2tp/subsystem_reload.go -- Reload, reloadRefused -->
<!-- source: internal/component/l2tp/subsystem.go -- Start, warnAwaitsRestart -->
<!-- source: internal/component/l2tp/pppoe/subsystem_reload.go -- Reload -->

## Documents

| Document | Summary |
|----------|---------|
| [bng-1-radius-attributes.md](bng-1-radius-attributes.md) | Routing RADIUS Access-Accept subscriber profile attributes to consumers |
| [bng-5-pppoe.md](bng-5-pppoe.md) | PPPoE access concentrator discovery, AC-Cookie, session tables, and CLI |
| [cos-vendor-radius.md](cos-vendor-radius.md) | Vendor-specific RADIUS attributes for class of service and rate limits |
| [cpe-1-pppoe-client.md](cpe-1-pppoe-client.md) | PPPoE client interface kind for CPE Ethernet uplinks |
| [followup-l2tp-call.md](followup-l2tp-call.md) | L2TPv2 initiator half for dialing tunnels and placing calls |
| [l2tp-9-observer.md](l2tp-9-observer.md) | Per-session lifecycle event rings and continuous echo quality measurement |
| [l2tp-10-metrics.md](l2tp-10-metrics.md) | Prometheus metrics for L2TP sessions and RADIUS servers |
| [subscriber-session-model.md](subscriber-session-model.md) | Unified subscriber session type, event namespace, and transport registries |
