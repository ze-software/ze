---
spec: onie-1-hardware-model
topic: Appliance
feature: installation
pages: docs/guide/appliance.md
compare: none: website/compare/nos.md says that Ze registers doctor checks for appliances, which is still right, and no comparison page discusses hardware models
---

## Before

The appliance builder had no name for a box. The facts of one box, such as its architecture, its serial console and the drivers it needs, had to be known and written by whoever built the image, and nothing listed the boxes the builder knew.

## After

A hardware model describes one box in one file, `deploy/appliance/models/<name>.model`, in the Ze source tree. `./bin/ze-host appliance model list` prints every model with its architecture and description, and `./bin/ze-host appliance model show <name>` prints every fact of one. Adding a box is adding a file. A file that breaks the format is reported with the file, the key and the accepted form, by both commands and by `./bin/ze-host doctor` as `doctor-appliance-model`, and the other models stay usable. `model list` then exits 1. A serial console is accepted only in a form that the kernel reads as exactly what it says. No model file is in the source tree yet, and this change makes no appliance build read a model.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
