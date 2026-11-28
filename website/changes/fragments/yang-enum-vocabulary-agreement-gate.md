---
spec: yang-enum-vocabulary-agreement-gate
topic: Diagnostics
feature: core-diagnostics
found-by: review
---

## Before

To capture BFD control packets, you had to start raw capture for all
available protocols. Asking for BFD alone failed command validation.
To send Ze's logs to the Linux kernel log, you had to select `kmsg` in
the environment. The config file rejected that setting.

## After

`show capture raw action start protocol bfd` starts only the BFD capture.
Use `show capture raw action dump protocol bfd format pcap` to retrieve it.
For decoded messages, `show capture` offers BGP and L2TP.

The config file now accepts `environment { log { backend kmsg; } }`.
Ze writes to standard error if it cannot open `/dev/kmsg` for writing.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
