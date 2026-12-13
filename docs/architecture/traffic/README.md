# Traffic Control and Accounting Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for Class of Service profiles, CoPP, traffic-control backends, eBPF byte accounting, and traffic aggregation.

| Document | Summary |
|----------|---------|
| [cos-dynamic.md](cos-dynamic.md) | Applying per-session 802.1p QoS profiles assigned through RADIUS |
| [cos-plugin.md](cos-plugin.md) | Named VLAN QoS profiles shared across BNG subscriber units |
| [cp-survival-2-copp-port179.md](cp-survival-2-copp-port179.md) | Control-plane policing protecting BGP TCP/179 from connection floods |
| [cp-survival-3-egress-cs6-sched.md](cp-survival-3-egress-cs6-sched.md) | DSCP CS6 u32 selector for egress BGP priority scheduling |
| [followup-vpp-traffic.md](followup-vpp-traffic.md) | VPP traffic backend support for DSCP, marks, prio qdiscs, and multi-class steering |
| [fw-7-traffic-vpp.md](fw-7-traffic-vpp.md) | VPP traffic-control backend programming policers from `traffic-control { }` |
| [fw-7b-backend-hardening.md](fw-7b-backend-hardening.md) | Context propagation and ops-seam unit testing for the VPP traffic backend |
| [tc-original-qdisc-restore.md](tc-original-qdisc-restore.md) | Persisting and restoring an interface's original root tc qdisc on withdrawal |
| [traffic-analysis-layers.md](traffic-analysis-layers.md) | Separating traffic measurement facts from DDoS and anomaly verdicts |
| [traffic-usage.md](traffic-usage.md) | Pure-Go eBPF TCX per-port, per-protocol, and per-IP byte accounting |
| [traffic-usage-monitor.md](traffic-usage-monitor.md) | Shared `trafficstat` aggregation layer over traffic collectors |
