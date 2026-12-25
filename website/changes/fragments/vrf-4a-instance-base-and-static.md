---
spec: vrf-4a-instance-base-and-static
topic: Kernel
feature: network-instance
pages: docs/guide/network-instances.md, docs/guide/static-routes.md, docs/guide/configuration.md, docs/guide/redistribution.md, docs/guide/authorization.md, docs/guide/tacacs.md, docs/guide/bfd.md, docs/guide/cli.md, docs/guide/command-reference.md, docs/guide/ddos-mitigation.md, docs/guide/health-checks.md, docs/guide/plugins.md, docs/guide/production-diagnostics.md, docs/guide/web-interface.md, docs/guide/as112.md, docs/features/interfaces.md, docs/plugin-development/protocol.md, docs/plugin-development/handlers.md, docs/plugin-development/commands.md, docs/plugin-development/schema.md, docs/guide/route-policy.md, docs/features/cli-commands.md
compare: website/compare/nos.md
checked: website/guides/index.md, docs/guide/policy-routing.md, website/use-cases/site-to-site-vpn/index.md, website/compare/bgp.md, website/developers/index.md, website/faq/faq.md, website/labs/l2tp-interop/index.html, website/use-cases/as112/index.md, website/use-cases/igp-edge/index.md
---

## Before

A network instance (VRF) had its interfaces and the routes to their networks. You could not write a static route in it, so an instance had no default route of your own choice.

Most commands answered for the default instance only. The kernel route list, the route lookup, `show mtu`, the support archive and the Routes page of the web interface showed no route of another instance.

If somebody deleted the Linux device of an instance, only a restart of Ze made it again. When BFD ran in a process of its own, its sessions in an instance also stayed down until a restart.

With static routes in named routing tables only, and no `fib` block, Ze did not load the plugin that writes routes to Linux.

On the Routes page of the web interface, a failed read of the routes looked like an empty table.

## After

Write static routes in the instance: `network { instance red { static { route 0.0.0.0/0 { ... } } } }`. They go to the table of `red` only, and Ze loads the plugin that writes routes to Linux. That plugin also turns on IP forwarding, unless you set the value yourself. Ze refuses a next hop interface outside the instance, and `bfd-profile` on such a route.

Put `network instance <name>` after the first word of a command to get the answer of one instance: `show network instance red rib static`, or `route`, `route lookup`, `rib`, `rib connected`, `rib rpf` and `mtu host`. Tab offers the names and the commands that work there, and Ze refuses the others. `| limit table red` filters the routes by the name of the instance.

The Routes page has a choice of instance and says when it cannot read the routes. The support archive has the routes of every instance. `ze interface network instance red routes` works while Ze is stopped. `show ddos | incidents` gives the instance of the attacked address in `network-instance`.

A right on the plain command covers every instance. To refuse one instance, add a `deny` entry for the full line, such as `show network instance red`. With TACACS+, the server is asked about the plain command, and a local `deny` entry can still refuse one instance. Accounting gets the full line.

The next commit that changes something under `network` or `interface` makes a deleted device again. BFD sessions follow the new device, also when BFD runs in a process of its own.

An instance accepts a `redistribute` block, but no routing protocol runs in an instance yet, so Ze refuses every rule in it for now.

A plugin of your own that announces or withdraws routes for redistribution must state the routing table of each change, `254` for the main table. Ze drops a change without it, and `ze show doctor` reports `doctor-redistribute-no-table`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
