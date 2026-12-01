---
spec: doctor-coverage-6-bgp-engine
topic: BGP
feature: system-readiness
---

## Before

A BGP peer that failed to start could leave its cause in the log. A repair could leave the peer waiting for a daemon restart.

## After

`show doctor` names held peers, the address family or setting at fault, and the editor command to repair it. Commit the repair to start eligible peers. The report also gives commands for BGP listener, queue and route-refusal problems.

When graceful restart is enabled, Ze reports a marker write failure to the caller and keeps serving. After repairing storage, follow the command in `show doctor` and retry the restart, reboot or full restore. A backup cannot carry restart permission to another router.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
