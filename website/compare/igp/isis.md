# IS-IS in daily use

## IS-IS

The IS-IS entries use Ze at [3451913435](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/) (2026-12-21).
We found no IS-IS chapter in the BIRD 2.20.1 or 3.4.1 manual, and no IS-IS daemon in
the OpenBSD 7.8 system source. Their cells therefore say No once, for the protocol
itself, and N/A for each part of it.

An FRR cell names the configuration command, or the source file, at release tag
`frr-10.7.1` (2026-08-31). FRR was not run for this table. Unclear means the inspected files did not establish support.

<!-- comparison:isis -->

<!-- source: internal/plugins/isis/spf/leak.go -- LeakPrefixes -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- leaf overload, leaf circuit-type, leaf metric-style, leaf key-chain -->
<!-- source: internal/plugins/isis/show.go -- hostnameFromLSP -->
<!-- source: internal/plugins/isis/adjacency/fsm.go -- bidirectional -->
<!-- source: internal/plugins/isis/packet/auth_verify.go -- VerifyPDU -->
<!-- source: internal/plugins/isis/redistribute/consumer.go -- InjectRoute -->

On Linux with the kernel data plane, IS-IS (Level 1 and Level 2, IPv4 and IPv6)
also runs inside named network instances (`network { instance <name> { isis { ... } } }`),
isolating adjacencies, LSDBs, routing tables, per-instance redistribution, and
`filter export` chains within the single `isis` plugin process while keeping SRv6
`locator-origin` and BGP-LS export in the default instance only.
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- grouping isis-instance-config, augment /network-instance:network/network-instance:instance -->
