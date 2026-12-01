---
spec: config-yang-compiled-at-build-time
topic: Config
---

## Before

Every daemon start parsed and resolved the built-in configuration schema.

## After

Ze builds its built-in configuration schema ahead of time. In a matched test
on an M4 Max with the full daemon and a BGP config, median time to ready fell
from 169 ms to 140 ms. The executable grew by 11.4 MB. Declared external
plugins still supply their schema at startup.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
