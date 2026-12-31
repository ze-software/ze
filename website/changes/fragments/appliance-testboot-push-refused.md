---
change: appliance-testboot-push-refused
topic: Appliance
found-by: review
---

## Before

After `ze appliance push --testboot`, the appliance runs from the root slot that the next update writes. A second push during that test boot, with a new signature, wrote over the system that was running. The guide says to reboot first, but the appliance did not check it.

Also, the update path `/update/boot`, which no Ze command uses, could make an appliance that runs from its second root slot start the other slot at the next boot.

## After

During a test boot the appliance refuses every update, before it writes anything, and the message gives the reboot command. To keep a tested image, the steps in the guide are the same as before: reboot, sign the image again, then push it without `--testboot`.

`/update/boot` now keeps the root slot that the appliance boots from. Only the switch or test boot step of an update changes the next boot.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
