---
spec: fib-nexthop-objects-vpp-metric
topic: Kernel
feature: route-installation
pages: docs/guide/configuration.md, docs/guide/vpp.md, docs/guide/ospf.md, docs/research/vpp-deployment-reference.md
compare: website/compare/igp.md
checked: website/faq/faq.md, website/labs/vpp-dataplane/index.html, website/compare/bgp/operations.md, website/compare/nos.md
---

## Before

- Equal-cost multipath routes in `fib-kernel` used inline `RTA_MULTIPATH` attributes on each route instead of reusable kernel nexthop objects (`RTM_NEWNEXTHOP` / `RTA_NH_ID`).
- On `fib-vpp`, precomputed OSPF LFA and TI-LFA `Backup` paths were ignored rather than installed with VPP `FibPath.Preference`, and neither `vpp-blackhole-drop` nor `fib-kernel-vpp-parity` functional proofs existed (keeping `route-installation` and `rfc-7999-blackhole` marked `partial`).

## After

- `fib-kernel` now allocates and reference-counts `rtprotZE` Linux nexthop member objects and `NEXTHOP_GRP_TYPE_MPATH` groups (`RTM_NEWNEXTHOP` / `RTA_NH_ID`) for ECMP routes with strict route-before-group-before-member teardown, startup sweep, and shutdown flush, while keeping single-path, discard, and kernel LFA backup rewrites direct and preserving `RTA_PRIORITY = routePriority(Distance, Metric)`.
- `fib-vpp` now programs OSPF LFA and TI-LFA `Backup` paths natively alongside primary and ECMP paths using `FibPath.Preference` (`0` primary, `1` backup, with uniform-mode MPLS repair labels when supplied) for dataplane failover in VPP v26.06 with no control-plane rewrite, while keeping `FibPath.Weight` independent of route metric and stripping backups on discard routes. VPP remains post-release and unsupported in the first release.
- Functional tests `test/plugin/fib-kernel-vpp-parity.ci`, `test/vpp/vpp-blackhole-drop.ci`, and `test/vpp/vpp-fib-lfa-backup.ci` plus live VPP v26.06 failover test `TestVPPFibBackupFailoverDeployment` prove effective kernel/VPP parity, `FIB_API_PATH_TYPE_DROP` blackholing, and `FibPath.Preference` failover, completing the `route-installation` and `rfc-7999-blackhole` declarations (`Scope: complete`).

<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- nexthopManager, buildMultiPathTargets, addECMPNexthopRoute, replaceECMPNexthopRoute -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- addRichRoute, replaceRichRoute, delRichRoute -->
<!-- source: internal/plugins/fib/vpp/tables.go -- vppChangeOf, mapPathTables -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- singlePathPush, hasRichFields, changeToRichRoute -->
<!-- source: internal/plugins/fib/vpp/backend.go -- govppBackend.addRichRoute, govppBackend.buildRichFibPath -->
<!-- source: internal/test/cli/cmd_vpp_stub.go -- decodeIPRoute, decodeFIBPath -->

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
