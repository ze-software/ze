---
spec: policy-composable-statement-rules
topic: BGP
feature: route-policy
---

## Before

Route policy split matching and attribute changes across two separate constructs: `policy { match }` could only pass or drop routes with no fall-through between rules, while `policy { modify }` ran as a separate plugin and only matched communities on BGP. Operators could not assign different `local-preference` or community sets to different prefix ranges on the same peer, and chaining multiple allow-lists under `final reject` intersected them instead of accepting a route that matched any of them. In addition, `prefix-list` keyed entries by prefix (preventing multiple length ranges on the same base prefix such as `/0..7` and `/25..32` on `0.0.0.0/0`), required a per-entry `action`, and defaulted an omitted `le` to `/32` or `/128` instead of an exact match.

## After

Ze replaces `policy { match }` and standalone `policy { modify }` with unified, in-process `policy { statement <name> { rule <name> { ... } } }` blocks across BGP, Loc-RIB, IGP export, and `redistribute`. Each rule combines optional `when` conditions, optional `set`/`del`/`increment`/`decrement` edits, and one of four actions: `accept` (immediate chain accept), `deny` (immediate chain drop), `next` (step to the next rule in the same statement, walking into `default` on the last rule), or `continue` (exit the statement past `default` to the next statement in `filters [ ... ]`), with `default` defaulting to `continue` and `final` using `accept` or `deny`. Match lists (`prefix-list`, `as-path-list`, `community-match`) are pure data with no per-entry `action`; `prefix-list` entries are keyed by name and default to exact match when `ge` and `le` are omitted; and rules can also match prefixes inline via `when { prefix <cidr> { ... } }`. When a packed BGP UPDATE carries prefixes that hit rules producing distinct attribute edits, Ze splits the accepted prefixes by attribute delta into separate rewritten UPDATEs while keeping single-outcome evaluation zero-allocation and always running post-policy egress rules (`next-hop:auto`, `NO_EXPORT`, `LLGR_STALE`, and eBGP `LOCAL_PREF` stripping) after an immediate `accept`. `show policy list`, `show policy chain`, and `show policy test` report per-rule traces and split groups, and `ze config validate` / `ze doctor` warn when a statement's last rule uses `action next` with `default deny`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
