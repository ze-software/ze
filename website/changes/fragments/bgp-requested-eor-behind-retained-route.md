---
spec: bgp-requested-eor-behind-retained-route
topic: BGP
found-by: review
---

## Before

When an API process announced a route and immediately requested an End-of-RIB
marker during session establishment before the BGP RIB finished admitting the
peer, the End-of-RIB marker could leave the socket ahead of the announced route.

## After

An explicitly requested End-of-RIB marker from a process that holds an active
origin route for that peer and address family waits behind the peer's initial
replay fence until the RIB finishes writing its initial retained routes, so the
announced route reaches the peer before the End-of-RIB marker.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
