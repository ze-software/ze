---
spec: config-list-entry-insert
topic: Config Editor
feature: configuration
pages: docs/guide/config-editor.md, docs/guide/web-interface.md
compare: none: no comparison page describes how an operator orders list entries (searched docs/comparison.md, website/compare and website/data/comparisons for insert and reorder)
checked: docs/features/configuration.md, docs/guide/firewall.md, docs/guide/ipsec.md, docs/guide/authorization.md, docs/guide/audit.md
---

## Before

To put a firewall term, a BGP peer or any other list entry in another place, you
deleted it, typed all of it again, and did the same for each entry that had to follow
it. `insert` placed members of a leaf-list only.

`ze doctor` warned about a firewall chain that can drop ESP, and its fix added the
`accept-esp` term at the end of the chain, behind the term that drops ESP.

When the web editor refused a change that your profile does not allow, it said
"forbidden" and nothing else.

## After

`insert firewall table wan chain input term allow-ssh before drop-all` moves the term.
It works for every list whose entries have a key, with `before` or `after`, in the SSH
editor, on the console, in `ze config edit` and in the browser terminal. Tab completes
the entries and the position. Inside an entry, `insert before drop-all` moves the entry
you are in. The entry keeps its content.

In a session the move is a pending change, which you save, resume, discard and commit
like any other. Where the order has a meaning, as for firewall terms, `show | compare`
shows the move. For other lists the comparison stays empty, and the committed file still
has the new order.

A commit stops when the entry you moved, or the one you named, is not in the
configuration any more, and when another commit gave the entry you moved another place.
It shows both places and the commands that go on.

The REST, gRPC and gNMI interfaces have no request that moves an entry.

The fix that `ze doctor` prints for a chain of Ze's own firewall now has the `insert`
line that puts `accept-esp` first.

The web editor names the permission you lack, says that nothing was changed, and says
what to ask an administrator for.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
