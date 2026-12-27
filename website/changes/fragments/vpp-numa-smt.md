---
spec: vpp-numa-smt
topic: VPP
feature: none: VPP host tuning (NUMA/SMT readiness, net.core.rmem_max floor, and DPDK queue bounds) is post-release VPP work spanning host-inventory, kernel-tunable-management, and system-readiness with no standalone VPP feature declaration
pages: docs/guide/vpp.md, docs/guide/appliance.md, docs/guide/command-reference.md
compare: none: VPP is post-release and comparison tables under website/compare/ do not list VPP host tuning or queue bounds
checked: website/compare/nos/platform.md, website/use-cases/appliance-lifecycle/index.md
---

## Before

On multi-socket or SMT Linux hosts, `ze doctor` did not check whether VPP worker cores shared NUMA nodes with DPDK PCI devices, whether VPP workers shared physical cores with unisolated SMT hardware threads, whether per-node hugepages satisfied VPP's `buffers-per-numa` demand, or whether `kernel.numa_balancing` was active. Appliance manifests under `image.hugepages` accepted only a global `size` instead of per-NUMA-node counts. When VPP's `linux-nl` plugin requested `nl-rx-buffer-size 67108864` on a host whose `net.core.rmem_max` was lower (such as `4194304`), the kernel silently clamped VPP's netlink receive socket, and commits setting `sysctl setting net.core.rmem_max` below 64 MiB passed validation beside VPP. Configuring `vpp dpdk interface <pci> rx-queues` or `tx-queues` above the kernel NIC's channel maximum also passed `ze config validate`, commit, and `ze doctor` before failing or falling back at VPP startup.

## After

On multi-socket or SMT hosts, `ze doctor` warns on VPP worker/DPDK-NIC NUMA mismatches and active `kernel.numa_balancing` (`doctor-vpp-numa-alignment`), unisolated worker SMT siblings (`doctor-vpp-smt-siblings`), and per-NUMA-node hugepage shortfalls (`doctor-vpp-hugepages`), while single-socket non-SMT hosts stay silent. `show host | cpu` and `show host | nics` expose multi-node `numa-nodes`/`numa-node` and `smt-siblings` fields, and `image.hugepages.nodes` in appliance manifests emits sorted `hugepages=<node>:<count>` and `numa_balancing=disable` kernel arguments. Managed VPP with LCP enabled enforces `net.core.rmem_max >= 67108864` through sysctl floor precedence before VPP starts (preserving higher host values, blocking lower runtime writes, refusing lower operator settings at commit, and releasing the floor on stop or disable), and claims `kernel.numa_balancing=0` on multi-node hosts. For DPDK interfaces still on a kernel driver, `ze config validate`, commit, and `ze doctor` refuse `rx-queues` and `tx-queues` counts above `ETHTOOL_GCHANNELS` limits under `config-host-backend` with exact `set` fixes, `vpp-dpdk-queues` warns only when limits are unreadable on kernel/unbound devices (staying silent on `vfio-pci`), and VPP startup skips over-maximum queue directives with a `Warn` log (`doctor-vpp-dpdk-queues-skipped`) instead of blocking boot. VPP remains post-release and unsupported in the first release.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
