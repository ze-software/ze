---
change: l2tp-default-session-limit
topic: L2TP
---

## Before

An L2TP tunnel accepted 1,024 sessions unless the configuration set `l2tp { max-sessions }`. Ze refused the next subscriber in that tunnel with CDN Result Code 4 (no resources).

## After

An L2TP tunnel accepts 8,192 sessions unless the configuration sets `l2tp { max-sessions }`. A configuration that sets the value keeps it. The value 0 still means no limit.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
