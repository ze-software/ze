---
spec: onie-1-runtime-fragment-reader
topic: Appliance
feature: installation
pages: docs/guide/command-reference.md
compare: none: website/compare/nos.md says that Ze registers doctor checks for appliances, which is still right, and no comparison page discusses hardware models
---

## Before

A hardware model names the kernel drivers its box needs, and nothing compared them with the kernel configuration that Ze's appliance images are built from. A model could name a network driver that no configuration file requested. An operator would have learned of it from an installed box with no management port.

## After

`./bin/ze-host appliance model show <name>` compares the drivers of the model with the runtime kernel's configuration files in `deploy/kernel/runtime/`, and prints one warning for each driver they do not request in the form it needs: built in for a driver the box needs to boot, a module for a network port. The warning ends with the line to write and the file to write it in, and says when other kernels share that file. `./bin/ze-host doctor` gives the same warnings for every model, as `doctor-appliance-model`. When the files cannot be read, such as outside the Ze source tree, one warning says that the drivers were not checked. `model show` still prints every fact and exits 0. The comparison reads what the build is asked for, and does not prove what a built kernel holds.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
