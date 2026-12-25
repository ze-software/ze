---
spec: doctor-coverage-7-bgp-plugins
topic: BGP
feature: system-readiness
pages: docs/guide/health-checks.md, docs/guide/bmp.md
compare: none: neither comparison page describes the health checks of the BGP plugins
checked: docs/guide/production-diagnostics.md, website/use-cases/flowspec-injection/index.md, website/use-cases/transit-edge-rpki/index.md, website/use-cases/route-server/index.md
---

## Before

Many problems in route storage, BMP, RPKI, BGP roles and BGP healthchecks appeared only in the log. `show doctor` did not name them.

## After

`show doctor` reports these problems with their cause and a fix. Examples are an RPKI cache that does not answer, a BMP collector that is down and a healthcheck probe that failed. Before a start, `ze doctor` also names a configured address family that Ze cannot store and a BMP receiver address that Ze cannot use.

A commit now refuses a watchdog route that Ze cannot use. Ze previously logged it and accepted the commit. When the stored configuration already holds such a route, Ze starts, leaves down only the peers that the route reaches, and names each one in the log and in `ze doctor`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
