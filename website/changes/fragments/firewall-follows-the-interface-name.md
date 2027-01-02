---
spec: firewall-follows-the-interface-name
topic: Firewall
feature: firewall
pages: docs/guide/firewall.md, docs/guide/configuration.md, docs/guide/migrating-from-vyos.md
compare: none: website/compare/nos/security.md says that a rule can match interface groups, which stays right, and no comparison page says how a rule finds its network card
checked: docs/guide/network-instances.md, website/compare/bgp.md, website/compare/bgp/policy.md, website/compare/nos/interfaces.md, website/compare/nos/security.md, website/labs/appliance-install/index.html, website/labs/index.html, website/labs/vpp-dataplane/index.html, website/quality/qemu-interop-release.md, website/quality/quality.md, website/use-cases/fttp-cpe/index.md, website/use-cases/igp-edge/index.md
---

## Before

A firewall rule named an interface of the configuration, and Ze gave that name to
Linux as it was. When `ethernet uplink` found its card by `mac match` or `os-name`,
Linux called the card something else. A rule on `input-interface uplink` then matched
no packet, and nobody was told: a `drop` closed nothing, and a masquerade on `uplink`
translated nothing. NAT on VPP waited for a port with the name `uplink`.

On Linux before 6.16, a fast path (`flowtable`) on an interface that was not there
made Linux refuse every firewall rule, for example while a PPPoE session was down.

## After

A rule acts on the card of its interface, whatever Linux or VPP calls it. This holds
on Linux for filter rules, NAT, interface groups, fast paths, VLANs, the members of a
network instance and the IRR filter of a port, and on VPP for NAT and the members of a
network instance. When a card arrives, or comes back under
another name, Ze loads the rules for it within 5 seconds, with no commit. The show
commands print the name that you wrote.

A rule on a missing card stays in the ruleset and matches nothing, also when another
card has that name. Ze warns when two cards have the MAC address of an interface
(`doctor-firewall-interface-device`), and when the kernel or VPP refuses the rules for
a new card (`doctor-firewall-reapply`).

A commit refuses a rule on a pattern such as `up*` that fits an interface with a
`mac match` or an `os-name`, because Linux compares a pattern with its own names. The message gives
the commands for an interface group. A router that already has such a rule starts with
all its rules, and `ze show warnings` names the rule.

A fast path leaves out an interface that is not there, and gets it when it comes.

## Corrects

none

## Exposure

Exposed: a configuration with a firewall rule on an interface whose `mac match` or
`os-name` gives a card with another name. A rule that drops or rejects on such an
interface did not stop its packets. Not exposed: a rule on an interface whose name is
the name that Linux gives the card, on a bridge or on a PPPoE client, and a chain with
`policy drop` in which no later rule accepts those packets.

## Upstream

none

## Asked by

none
