---
change: container-storage-warning-at-90-percent
topic: Storage
---

## Before

`ze doctor` warned about a container's writable layer or volume only when its
usage was exactly at its storage cap or above it. When the kernel refuses a
write, it releases the space the write reserved. A container whose writes
were refused then stayed just below its cap, with no warning. For a writable
layer the only fix it gave was `ze clear container layer name`, which deletes
everything the container has written there.

## After

`ze doctor` warns under `doctor-container-storage-full` from 90% of the cap.
Below the cap the message is, for example, "container app writable layer is
nearly full (92 of 100 MiB)". At the cap it still says "reached its storage
cap". Both now show MiB in place of bytes. The cap itself did not change.

For a writable layer the fix is now a larger cap, with the value to set, for
example `set container instance app storage 200`. A running container restarts
and keeps its data. When a larger cap is already configured but not applied, the
fix is `ze request container restart name app`. When no larger cap helps, the
message says why, and the fix is the command that clears the layer. The fix for
a volume did not change.

For a configured container, only the writable layer of its current image is
reported. A full layer kept from the previous image gives no warning, because
nothing writes to it.

One large write to a very small cap can still be refused below 90%, with no
warning.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
