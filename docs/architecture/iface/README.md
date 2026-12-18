# Interface Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for Linux netlink interface management, logical name resolution, offloads, VLAN QoS maps, and monitoring.

| Document | Summary |
|----------|---------|
| [logical-name-resolution.md](logical-name-resolution.md) | Mapping Ze logical interface keys to kernel device names |
| [management.md](management.md) | Linux netlink interface lifecycle and YANG configuration model |
| [netlink-monitor.md](netlink-monitor.md) | Streaming kernel route, link, and address events through `monitor system netlink` |
| [offload.md](offload.md) | Per-interface ethtool offloads and RPS/RFS software packet steering |
| [vlan-qos-map.md](vlan-qos-map.md) | Ingress and egress 802.1p PCP to kernel priority maps on VLAN units |
