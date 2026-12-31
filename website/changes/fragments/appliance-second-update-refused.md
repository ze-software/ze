---
change: appliance-second-update-refused
topic: Appliance
found-by: review
---

## Before

An appliance checks the signature of every update. But between an accepted update and the reboot, it let another update start, and wrote that one into the slot it was about to boot before it compared the bytes with the signed statement. A bad second update was refused, and its bytes stayed in that slot.

## After

Once an update has reached the step that selects the next boot, the appliance refuses every other update until it reboots. It refuses before it writes anything. This is also true when that step failed.

`ze appliance push --no-reboot` works as before. A second push before the reboot is now refused, and the message gives the reboot command. You cannot replace a pushed image before the appliance has booted it: reboot, wait until it answers, then push again.

## Corrects

none

## Exposure

Appliances that verify signed updates, in the time between an accepted update and the reboot. An attacker needed the update token of the device and a second, newer statement with a valid signature. A device that reboots as part of the push was exposed only for that short time.

## Upstream

none

## Asked by

none
