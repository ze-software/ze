---
spec: vrrp-7-vpp
topic: VPP
feature: vrrp
pages: docs/guide/vrrp.md, docs/guide/vpp.md, docs/guide/dataplane-features.md, docs/research/vpp-deployment-reference.md, website/use-cases/igp-edge/index.md
compare: none: website/compare/nos/routing.md notes VRRP schema presence and compares NOS VRRP support without claiming VPP VRRP absence
checked: website/compare/nos/routing.md, website/compare/nos/architecture.md
---
## Before
Any VRRP group configured under `interface backend vpp` was refused by `ze:backend "kernel"` on `container vrrp` in `ze-vrrp-conf.yang`, and no VPP VRRP dataplane backend existed.

## After
IPv4 (`checksum rfc5798-compatible`) and IPv6 VRRPv3 groups on `ethernet`, `bond`, and `dummy` interfaces (and their VLAN units) now validate and run natively on VPP v26.06 via `vrrp_plugin.so` (`internal/plugins/vrrp/vpp`, gated under `ze_vrrp && ze_vpp` and dispatched through `internal/plugins/vrrp`'s `RegisterBackend` seam). Ze auto-enables `vrrp_plugin.so` in generated `startup.conf`, verifies live `binapi/vrrp` message CRCs (`doctor-vpp-vrrp-plugin`), protects hosting VPP interfaces with `RoleFeature`, tracks interface down/up priority decrements via `VrrpVrTrackIfAddDel`, survives VPP restarts cleanly, exports `ze_vrrp_state`/`ze_vrrp_transitions_total` and `vrrp:state-change` events from `VrrpVrEvent`, and serves `show vrrp` / `| statistics` from live `VrrpVrDump`, while still failing closed on `veth`/`bridge`, `version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds > 0`, and `!ze_vpp` builds.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
