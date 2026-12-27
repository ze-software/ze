# Operations

## Operations

<!-- comparison:operations -->

<!-- source: internal/plugins/fib/kernel/backend_linux.go -- netlinkBackend.addRoute -->
<!-- source: internal/component/bgp/plugins/rs/yang/ze-rs-conf.yang -- container route-server -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- findDynamicGroup, createDynamicPeer -->
<!-- source: internal/component/bgp/reactor/update_group.go -- UpdateGroupIndex -->

BFD in this table means a BGP session can react to loss of BFD connectivity.
[GoBGP][go-bfd] documents single-hop asynchronous operation. [rustbgpd][tour]
also supports multihop for static neighbors. The row makes no claim about IS-IS,
Demand mode or complete RFC coverage. [OpenBGPD templates][ob] accept incoming
peers within a configured prefix.

[Ze's route server][ze-rs] retains import-denied updates from route-server clients
in Adj-RIB-In. We found no Ze command that lists them as rejected.
A looking glass can expose a smaller set than the daemon retains.
Ze groups outbound updates by encoding context. Its [optional shutdown drain][ze-drain]
signals peers before closing sessions.

<!-- source: cmd/ze/hub/drain.go -- runStopDrain, stopSignals -->
<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain -->
<!-- source: internal/plugins/ospf/drain.go -- drainExternalMetric, graceReasonForCause -->
<!-- source: internal/plugins/isis/drain.go -- engine.drain -->
<!-- source: internal/component/bgp/reactor/update_group.go -- automatic grouping by sendCtxID -->
