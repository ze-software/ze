---
change: silent-plugin-names-its-timeout
topic: Plugins
found-by: review
---

## Before

When an external plugin connected and sent nothing at start, Ze stopped it and advised a longer `ze.plugin.stage.timeout`. When the plugin's endpoint had its own `timeout`, that advice changed nothing, because Ze uses the endpoint's value and does not read the other.

## After

The message names the setting that gave the limit: the `timeout` of the endpoint when it has one, and `ze.plugin.stage.timeout` otherwise.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
