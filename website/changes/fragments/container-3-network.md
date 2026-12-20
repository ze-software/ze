---
spec: container-3-network
topic: Appliance
feature: containers
---

## Before
Containers that Ze started had a loopback device and no network, no way to reach a gateway, no outbound translation, and no published ports. Firewall rules could not match traffic addressed specifically to the router itself, so a destination translation rule could not avoid capturing transit traffic.

## After
A container network creates a Ze-owned bridge (`zcn-NAME`) with its gateway address and optional IPv4/IPv6 prefixes, and each attached container receives a veth link created directly inside its network namespace with persistent addresses, derived MAC addresses, and IPv6 duplicate address detection disabled. Containers can share the host network namespace (`host-namespace network`, with conflicting `network`, `port`, and `net.*` `sysctl` entries refused) or run with no network. Outbound masquerade and published ports are contributed as Ze-owned `ze_container` and `ze_container6` firewall tables using the new `destination-local` match (`fib daddr type local`), which leaves transit traffic untouched. Published ports join Ze's listener conflict check, containers receive per-instance `/etc/resolv.conf` mounts, `show container network list` and `show container interface list` expose live state, and eight runtime doctor checks plus `container-fib-ipv4`/`container-fib-ipv6` kernel capability checks report misconfiguration, conflicts, disabled forwarding, empty resolvers, and blocked ports. Both internal and forked plugin modes work identically through owner-registered interface and firewall engine operations.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
