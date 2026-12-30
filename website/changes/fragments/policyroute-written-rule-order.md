---
change: policyroute-written-rule-order
topic: Firewall
---

## Before

The rules of a `policy route` ran in the order of their `order` value, lowest first. Two rules with the same value, or with none, ran in the alphabetical order of their names. The place of a rule in the configuration decided nothing, so moving a rule with `insert` changed the text and not the traffic.

## After

The rules of a `policy route` run in the order they are written, as the terms of a firewall chain do. `insert policy route wan rule a before b` moves a rule, and the new order takes effect at `commit`. The `order` setting is gone, and Ze refuses a configuration that has it: write the rules in the order of their values, then delete each `order` line. Rules without an `order` line ran by name, so check that they are written in the order you want. The policies themselves still run in the alphabetical order of their names.

When a commit from a remote session changes which rules run before a rule that drops or steers that session, Ze refuses a plain `commit now`, names the rule, and asks for `commit confirmed 120` or `commit now force`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
