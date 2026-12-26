---
spec: vpp-loopback-mac
topic: VPP
feature: interfaces
pages: docs/research/vpp-deployment-reference.md
compare: none: docs/comparison.md and website/compare/nos/interfaces.md describe Ze's interface backend abstraction without claiming VPP loopback default MAC behavior
checked: docs/features/interfaces.md, docs/guide/pppoe.md, docs/guide/vpp.md
---
## Before
Creating a `dummy` interface on the post-release VPP data plane sent an all-zero MAC address to VPP, so VPP assigned its instance-based default `de:ad:00:00:00:00` to the first loopback on every router. Two VPP routers therefore shared identical loopback MACs (and identical Linux Control Plane TAP MACs), causing L2FIB MAC-move violations if bridged as a BVI.

## After
Newly created `dummy` interfaces on the VPP data plane automatically receive a deterministic, host-unique, locally-administered unicast MAC address derived from the router's stable machine ID and the configured interface name before the interface and its Linux Control Plane TAP are created. The MAC stays stable across recreates and VPP restarts, explicit `mac { address ... }` overrides continue to apply and restore back to the derived MAC when removed, and already-running VPP loopbacks adopted on reconnect keep their existing MAC without L2 churn.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
