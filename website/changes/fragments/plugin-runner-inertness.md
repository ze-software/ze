---
spec: plugin-runner-inertness
topic: Plugins
feature: plugins
found-by: review
---

## Before

A plugin whose Stage 1 startup declaration failed or was aborted could already have swept host containers, opened Linux netlink handles and installed MPLS guard routes, loaded or closed IPsec and traffic-control dataplanes, launched background goroutines, attached EventBus or rate-tracker subscriptions, allocated the process-wide Loc-RIB, or cleared live process-wide globals owned by another running instance.

## After

Every compiled-in plugin runner now stays strictly inert until Stage 1 startup registration succeeds: host operations, worker goroutines, bus subscriptions, Loc-RIB bindings, and process-global publications happen only after Stage 1, and every teardown path runs inside an ownership-guarded defer so Stage 1 aborts leave host and daemon state untouched. A composition-root static and runtime test suite enforces this across all registered plugins.

## Corrects

none

## Exposure

Any configuration whose startup aborted at Stage 1 (for example, a rejected plugin declaration or tier startup abort) alongside compiled-in plugins such as `container`, `fib-kernel`, `ike`, `traffic`, `interface`, `sysctl`, BGP plugins, routing protocols, or DDoS/monitoring plugins. Normal healthy startups were unaffected.

## Upstream

none

## Asked by

none
