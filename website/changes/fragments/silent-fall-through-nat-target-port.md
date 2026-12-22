---
journal: silent-fall-through 2026-12-22
topic: Firewall
found-by: upstream
---

## Before

A firewall rule with `snat to 10.0.0.1:0` or `dnat to 10.0.0.1:` was accepted.
Ze installed it without a port and said nothing.

## After

Ze refuses a NAT target with port 0, or with a colon and no port. This covers
address ranges, port ranges and IPv6. The message names the value and gives the
two corrections: write the address alone, or a port from 1 to 65535.

Before an upgrade, run `ze config validate <file>` on your configuration. The
firewall must load before Ze goes into service, so a saved configuration with
such a target keeps Ze out of service until you correct it.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
