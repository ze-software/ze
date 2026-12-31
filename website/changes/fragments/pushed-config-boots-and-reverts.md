---
spec: pushed-config-boots-and-reverts
topic: Config
feature: config-rescue
pages: docs/guide/appliance.md
compare: website/compare/nos.md
checked: docs/guide/configuration.md, docs/guide/operations.md, website/use-cases/fleet-management/index.md
found-by: review
---

## Before

A configuration copied to `/perm/ze/config-pushed.conf` ran only on the first start
of an appliance. On every later start Ze printed that it used the file and ran the
stored configuration. A valid file stayed in the inbox, a refused one was deleted,
and when a BGP session closed in the first 30 seconds the log said that Ze had
reverted the configuration, although nothing changed.

## After

Ze gives the file one try at the next start. The stored configuration does not
change until Ze serves with the file. Then the file is the active configuration, it
is removed from the inbox, the previous configuration is in the history, and a
commit made afterwards stays. When the start does not get that far, Ze runs the
configuration it already had and keeps the file, unchanged, as
`/perm/ze/config-pushed.conf.refused`, with the reason and the command that uses it
again on the console and in the log. A valid file whose first start is cut by a
power failure is kept in the same way and must be pushed again. There is no 30
second monitor and no automatic undo: `ze config rollback` goes back.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
