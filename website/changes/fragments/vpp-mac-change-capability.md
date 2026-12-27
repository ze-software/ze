---
spec: vpp-mac-change-capability
topic: VPP
feature: interfaces
pages: docs/features/interfaces.md, docs/guide/vpp.md, docs/research/vpp-deployment-reference.md
compare: none: website/compare/nos/interfaces.md describes Ze's interface backend abstraction without claiming VPP MAC-change verify or apply refusal behavior
checked: docs/guide/pppoe.md, website/compare/nos/interfaces.md
---
## Before
Configuring `mac { address ... }` on an interface backed by the post-release VPP data plane passed commit verification even on interfaces that have no L2 hardware address (such as `local0` or L3 tunnels). The commit only failed partway through apply, rolling back earlier interface steps with a bare numeric error (`ifacevpp: SwInterfaceSetMacAddress retval=-9`) that did not name the interface, VPP device class, requested MAC address, error cause, or fix command.

## After
Live commit verification inspects VPP's live interface details read-only and refuses MAC address changes on interfaces with no L2 hardware address before any interface is modified, naming the interface, VPP device class, requested MAC address, cause, and the exact `delete ... mac address` command. Capable VPP L2 interfaces (such as loopbacks) continue to accept and apply configured MAC overrides, and any apply-time VPP refusal (such as a driver refusing the change with `UNIMPLEMENTED` or an unknown interface index) now returns a structured operator error naming the interface, VPP device class, requested MAC address, named VPP error cause, and runnable inspection command while rolling back cleanly.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
