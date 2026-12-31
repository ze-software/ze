---
spec: doctor-coverage-10-forwarding-vpp
topic: VPP
feature: system-readiness
pages: docs/guide/vpp.md, docs/features/interfaces.md
compare: none: no comparison page lists internal VPP doctor diagnostic codes
checked: docs/guide/health-checks.md, docs/guide/production-diagnostics.md
---

## Before

`ze doctor` and `show doctor` had gaps across the VPP data plane: host CPU, hugepage, DPDK, and VPP socket unreachable findings lacked structured `Fix` commands; a configured DPDK NIC left bound to `vfio-pci` while VPP was stopped produced no finding; failed VPP stats polling or disabled stat groups, managed VPP crash-loop restarts, and `interface backend vpp` configured without a running VPP component were omitted from runtime checks; connected VPP interface name-map failures, inactive VPP IPv6 DAD monitoring, missing VPP FIB writers, leftover Ze NAT44 static mappings, and leftover Ze policers or classify tables went unreported, while DHCPv6 logged outdated text implying VPP never reports DAD; failed VPP FIB routes lacked failure age; and warning/error log lines across VPP components lacked diagnostic codes.

## After

VPP readiness and runtime doctor checks now report every VPP failure class with structured `Fix` commands, and both VPP health rows (`vpp-stats` and `vpp`) map explicitly to their runtime doctor checks (`vpp-runtime-stats`, and `vpp-api-socket` plus `vpp-recovery`):

- **Structured fixes and DPDK left-bound detection:** Host CPU isolation, hugepage, DPDK, and VPP socket findings all provide explicit `Fix` commands or config leaves, and `vpp-dpdk` warns under `doctor-vpp-dpdk-left-bound` with an unbind command when a configured DPDK PCI device stays bound to `vfio-pci` while VPP is stopped.
- **VPP recovery and stats health coverage:** `vpp-recovery` surfaces managed VPP crash-loop restarts and `interface backend vpp` started without a running VPP component under `doctor-vpp-recovery`, and `vpp-runtime-stats` surfaces failed stats polling (`ze_vpp_stats_up == 0` or per-group failures) and all-disabled stat groups under `doctor-vpp-stats`.
- **Interface, FIB, firewall, and traffic runtime checks:** Operators now see `doctor-iface-vpp-name-map-empty`, `doctor-iface-vpp-dad-inactive` (only when `ip6_dad` setup fails or is inactive while VPP is connected, with updated DHCPv6 log wording), `doctor-fib-vpp-no-writer`, `doctor-fib-vpp-route-failed` with failure age, `doctor-firewall-vpp-orphan-nat`, and `doctor-traffic-vpp-orphan` (counting only Ze-tagged VPP objects), and all warning/error log lines carry declared diagnostic codes.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
