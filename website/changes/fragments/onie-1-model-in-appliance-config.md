---
spec: onie-1-model-in-appliance-config
topic: Appliance
feature: installation
pages: docs/guide/appliance.md, docs/guide/command-reference.md
compare: none: docs/comparison.md and website/compare/bgp.md mention no hardware model, kernel profile or appliance init, and the cells of website/compare/nos.md that cite the appliance commands are still right
---

## Before

An operator who built an appliance for a box had to know its architecture and its installer kernel profile, and write both in a JSON file. `./bin/ze-host appliance model list` printed the hardware models, but no build read one.

`./bin/ze-host appliance init` also dropped some options without a word. `--managed` beside `--config` created an unmanaged appliance. `--batch` ignored every other option and a name. An option after the appliance name was ignored.

## After

`./bin/ze-host appliance init --model <model> <name>` creates an appliance for a box. It writes the model's name as `image.model` and takes the architecture from the model. `kernel` and `iso` read the installer kernel profile from the model file at each run, so a correction there reaches every appliance of that model. A profile stated in `image.kernel-profile` or with `kernel --profile` wins. A `--config` file can state `image.model` too, and the model then fills an architecture the file leaves out. `show` prints the model.

`init`, `build`, `iso` and `kernel` refuse an appliance whose architecture is not its model's, and one that names a model Ze does not know. Each refusal names the config file and ends with the fix. The models are files of the Ze source tree, so commands for an appliance with a model run from the top of that tree. An appliance with no model builds as before.

`--managed` now wins over a `--config` file. `init` refuses another option or a name beside `--batch`, an empty `--batch`, and anything after the appliance name. A script that passed one of these gets an error where it was ignored before.

The builder uses the architecture and the installer kernel profile of a model. It does not put the model's serial console or drivers into an image yet, and no model file is in the source tree yet.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
