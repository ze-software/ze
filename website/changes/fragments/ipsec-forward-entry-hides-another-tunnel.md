---
spec: ipsec-forward-entry-hides-another-tunnel
topic: IPsec
feature: ikev2-engine
pages: none: docs/guide/ipsec.md was updated by dff9290b98
compare: none: no comparison page names a hub, its branches or the order of IPsec entries
checked: website/use-cases/site-to-site-vpn/index.md
---

## Before

Ze was the hub of two policy-based IPsec tunnels on the Linux kernel, and the
two branches had different `policy-priority` values. With both tunnels up, what
the branch with the higher number sent to the other one was dropped at the hub.
So not even a ping between the two branches got an answer. Nothing left in the
clear. With one number for both, which is the default, the branches reached each
other.

## After

The branches reach each other through the hub, whatever their `policy-priority`
values.

Two branches that the drop kept apart now reach each other too. To keep them
apart, write a `discard` in `vpn ipsec policy` with an `order` before both
tunnels. Ze says so when such an entry cannot work:

- A commit refuses a `discard` that names only what two branches send to each
  other and has an order between their tunnels. The message gives the order that
  works. Ze still starts with such an entry, logs an error, and `ze doctor`
  reports it.
- A commit accepts with a warning a `discard` behind both tunnels, and one between
  them that names other packets too.

With different numbers, a head office whose remote side contains the networks of
both branches can send to one branch with a source address of the other. Give
both branches the same `policy-priority` to stop that.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
