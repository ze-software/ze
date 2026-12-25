---
change: container-config-commit-during-start
topic: Config
found-by: review
---

## Before

A configuration commit that arrived while a container was starting could be
missed. A container whose settings changed kept running on its old ones until
something else restarted it. A container the commit removed kept running, and
so could one it disabled while `ze request container restart name` was starting
it. A container whose image was absent could keep waiting for that image after
the commit named another one.

## After

The start finishes, then the container follows the committed configuration. A
changed container is restarted once on its new settings. A disabled or removed
one is stopped, and a disabled one is shown as `disabled`. A container whose
image the commit changed looks for the new image.

A commit that does not change the container, or changes only its health check
or its description, does not restart it.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
