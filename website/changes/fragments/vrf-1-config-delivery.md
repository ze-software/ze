---
spec: vrf-1-config-delivery
topic: Config
feature: network-instance
pages: docs/guide/command-reference.md, docs/guide/configuration.md
compare: none: Ze still refuses every named network instance, so website/compare/nos.md stays right to say that VRF is not present
---

## Before

Ze had no command and no config block for network instances (VRFs). A `network { instance red { ... } }` block was refused as an unknown keyword.

An unknown config keyword that was close to no valid one was refused with its name alone, so the operator had to look up what the block accepts.

## After

`show network instance` lists the network instances with their kernel routing table. It answers one row on every router: `default`, table 254 (the main routing table of Linux), `active`. `| limit name <name>` and `| limit table <id>` narrow it, and a value that no instance has is refused with the values that exist.

Ze now reads the `network { instance <name> { table <id>; interface [ ... ]; } }` block, but **a named instance is still refused**: this version runs only the default one. A wrong instance is refused for its mistake first: a reserved name (`default`, `all`, `lo`), a name an interface already has, a table outside 1000 to 1999, or a table or an interface that two instances use. A correct one is refused because Ze cannot run it yet. `ze config validate` gives the problem, the reason and the fix of each refusal. `show config validation <file> | json` also gives its code: `config-network-instance`, or the code of the value check for a table out of range.

An unknown config keyword that is close to no valid one is now refused with the keys its block accepts, at most 20 of them. This applies to every block, in both config formats.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
