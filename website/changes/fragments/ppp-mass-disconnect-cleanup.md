---
change: ppp-mass-disconnect-cleanup
topic: L2TP
---

## Before

When thousands of L2TP or PPPoE subscribers disconnected together, Ze removed their network interfaces one at a time. The interfaces of subscribers who had left could stay in the interface list for a minute or more on a busy machine.

## After

On Ze's own kernel, Ze removes the interfaces of subscribers who leave together in groups of up to 64. A test in a virtual machine disconnected 8,000 simulated L2TP subscribers, and their interfaces went in about half the time. A subscriber who leaves alone does not wait for a group. On a Ze kernel built before this change, Ze removes them one at a time, as before.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
