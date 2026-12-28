# FIB Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for forwarding information base programming across the Linux kernel and VPP backends.

| Document | Summary |
|----------|---------|
| [fib-depth-4-srv6.md](fib-depth-4-srv6.md) | SRv6 ingress encapsulation programming in the kernel and VPP FIB backends |
| [fib-vpp-route-ownership.md](fib-vpp-route-ownership.md) | Route ownership tagging, stale IP route sweeping, and the routes VPP refused or did not answer for, in `fib-vpp` |

## Kernel ECMP Nexthop Objects

In `fib-kernel`, single-path routes, discard routes, and kernel LFA/TI-LFA backup rewrites stay direct `netlink.Route` installs (`buildRichRoute`), preserving `RTA_PRIORITY = routePriority(Distance, Metric)` and avoiding unnecessary object churn. Equal-cost multipath routes yielding two or more distinct forwarding targets (`buildMultiPathTargets`) allocate reference-counted `rtprotZE` Linux member nexthops (`NHA_OIF` resolved via `RouteGetWithOptions` when gateway-only, `Nhmsg.Family = AF_INET6` for IPv4-via-IPv6, `RTNH_F_ONLINK`, and per-member `NHA_ENCAP`) and a `NEXTHOP_GRP_TYPE_MPATH` group above `0x40000000` via `RTM_NEWNEXTHOP`, point the route at the group via `RTA_NH_ID`, and release obsolete groups before unreferenced members on replace, withdraw, startup sweep, and stop flush.

<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- nexthopManager, buildMultiPathTargets, addECMPNexthopRoute, replaceECMPNexthopRoute, rawNexthopNetlinkOps -->
<!-- source: internal/plugins/fib/kernel/backend_replay_linux.go -- reassertRichRoute -->
<!-- test: internal/plugins/fib/kernel/nexthop_group_integration_linux_test.go -- TestKernelNexhopGroupIntegration -->
