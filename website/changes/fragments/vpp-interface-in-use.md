---
spec: vpp-interface-in-use
topic: VPP
feature: none: VPP interface role validation is a post-release verification guard across existing VPP dataplane features rather than a new feature declaration
pages: docs/research/vpp-deployment-reference.md
compare: none: website/compare/nos.md does not claim Ze lacks VPP interface role conflict checks or referenced-interface deletion guards
---

## Before

With `interface backend vpp`, a configuration could assign the same interface or VLAN sub-interface to incompatible VPP dataplane roles at the same time — such as using a SPAN mirror destination or a bond member alongside `traffic control`, or pairing a dummy interface with LCP while also targeting it as a mirror destination — and pass `ze config validate`, commit, reload, and `ze doctor`. Removing a previously declared physical, dummy, or VPP tunnel interface (`gre`, `gretap`, `ipip`, `vxlan`), a VLAN sub-interface, or a parent interface whose VLAN sub-interface was still referenced by `traffic control` or a bond also passed commit and reload before failing at apply.

## After

`ze config validate`, editor/API/web commits, and daemon reloads reject incompatible VPP interface role combinations symmetrically before apply, naming the affected interface, both conflicting references, why VPP cannot apply both, and the fix command. `ze doctor` reports pre-existing role conflicts under `doctor-vpp-interface-in-use` while `ze start` stays unblocked. Commits and reloads also reject deleting any previously declared interface, tunnel, VLAN sub-interface, or parent of a referenced VLAN sub-interface while a registered VPP feature, mirror, or bond still references it, naming the exact removed target and referencing configuration. Compatible combinations (such as LCP pairing with `traffic control` or PPPoE), unreferenced dummy deletions, and static single-file configs that reference undeclared interfaces remain accepted. VPP remains post-release and is not supported in the first release.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
