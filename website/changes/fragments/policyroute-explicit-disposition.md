---
change: policyroute-explicit-disposition
topic: Firewall
---

## Before

A `policy route` rule accepted `table` or `next-hop` on its own without saying whether evaluation should stop or continue, and refused pairing `table` or `next-hop` with `accept`. In nftables lowering, `table` and `next-hop` rules omitted a terminal `accept` verdict and silently continued evaluating later rules in `ze_pr`, so a later matching rule could overwrite an earlier rule's routing mark.

## After

Every `policy route` rule must now state an explicit disposition: `accept`, `drop`, or `continue`. Routing targets (`table` and `next-hop`) and `tcp-mss` combine with `accept` (stopping `ze_pr` evaluation after setting the fwmark) or `continue` (advancing to later rules), while `drop` cannot combine with `table`, `next-hop`, or `tcp-mss`. Missing dispositions, conflicting dispositions, and conflicting routing targets are refused at commit time.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
