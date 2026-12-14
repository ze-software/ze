# Ruling: the essential services hold the boot, every other service is additional

- **Date:** 2026-11-29
- **Owner:** Thomas Mangin
- **Context:** Two rulings disagreed about a plugin written in the config that fails at boot: `plan/records/ruling-ze-always-starts.md` (ze always starts) and choice A of `plan/records/ruling-optional-plugin-boot-failure.md` (a block the config writes that fails stops ze). The main session recommended that ze always start and leave any failed plugin out.

## Current scope, 2026-12-14

Thomas confirmed existing plugin failure handling is sufficient. Requirements
7 through 12 and the management-only recovery proposal are withdrawn. The
earlier discussion below is historical. Keep the current handling of invalid
service blocks, plugin failures and reloads. No plugin declaration or recovery
mode is a prerequisite for policy groups, service access or configuration order.

[Configuration apply order](../../docs/architecture/config/apply-ordering.md#management-and-routing)
remains in scope under requirements 13 through 16. See the
[current plugin behavior](../../docs/architecture/core-design.md#plugin-failure-decisions).

## Decision

His words, as voice-transcribed:

> "that was not what was agreed. you simplified what I indicated. What would happen to a router where the firewall plugin do not start - hacked! what I said is that it was better to ensure that we could start the software. we have not define what is "additional" and what must hold the router start. interface and firewall must always run. The routing also. Every other service could be missing and it would not prevent the engineer to fix it."

Asked which services "the routing" covers, he answered: "FIB, RIB, IGP and BGP".

## What this requires

1. The essential services are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS) and BGP. When one fails at boot, ze does not start in service.
2. Every other service is additional: a boot failure leaves it out, ze starts, and the log and `ze doctor` report it with its fix.
3. Essential or additional follows from what the service is, declared by the plugin in its own registration; writing a block in the config does not make a service essential, and leaving it out does not make it additional.

## What this changes

- `plan/records/ruling-ze-always-starts.md`: "No service's configuration makes `ze start` exit" now holds for the additional services only.
- `plan/records/ruling-optional-plugin-boot-failure.md`, choice A: "A block the config writes that fails still stops ze" is replaced by requirement 3: a written block of an additional service that fails is left out.

## Static routes, RPKI and the BGP filters

Asked whether static routes and the BGP plugins that decide what BGP accepts or sends are essential, he answered, as voice-transcribed: "static routes: yes - RPKI: no, BGP filtering: yes".

4. Static routes are essential.
5. The BGP filters are essential: every `filter_*` plugin under `internal/component/bgp/plugins/`, `filter_modify` and `filter_irr` included (he confirmed "yes include all plugins"). An IRR server that cannot be reached at boot is missing data, not a plugin that failed to start, so it does not hold the boot. A router that starts without the policy that limits what it accepts and sends is the same exposure as one without its firewall.
6. RPKI is additional, with its decorator (`rpki`, `rpki_decorator`): BGP runs without route origin validation until it is fixed.

## The operator decides, in a `plugin { mandatory { } }` section

Asked what a reload does with a plugin dropped at boot, he replaced the split above with an explicit section, as voice-transcribed:

> "we should have a configuration section with all the plugin which would be implied (not shown unless using | implied) called plugin { mandatory { } } and by default all plugin register their name and the value is yes. If a user set the value as no in that section for a plugin it is allowed to failed at start, otherwise it is not. much simpler explicit."

Asked whether each plugin should register the value requirements 1 to 6 give it, he answered: "for the default I was conflicted but I now believe that all plugin should be yes and only the operator can decide to make them no".

7. Every plugin registers its own name in `plugin { mandatory { } }` with a default value it declares in its own registration; no central list names them. Every plugin Ze has today declares `yes`; a plugin may declare `no` (he added: "all our current plugin are yes, but a plugin could say no"). The registered entries are implied: `show config` hides them and `| implied` shows them, marked as implied.
8. A plugin whose value is `yes` that fails at start stops ze from starting in service, and the same failure on a reload refuses the reload.
9. Only the operator makes a plugin optional, by writing `no` for it. A plugin whose value is `no` that fails at start is left out; ze starts, and the log and `ze doctor` report it with its fix.
10. Requirement 3 is replaced: what the plugin is no longer decides whether its failure holds the boot; the value in this section does. Requirements 1, 2, 4, 5 and 6 no longer set a default, and what they still decide is open (below).

11. The operator may write `no` for any plugin, the services requirements 1, 4 and 5 name included; the commit is accepted. Asked whether a commit writing `firewall no;` is refused or accepted with a `ze doctor` warning, he chose the warning: "b".
12. While a plugin of a service requirements 1, 4 and 5 name is set to `no`, `ze doctor` warns that the router may come up without it. Each such plugin declares in its own registration that it is warned about; no central list names them.

## Startup order, 2026-12-13

**Clarification, 2026-12-14.** Thomas said, "the startup order is not important what is really important is the apply order of the configuration". In requirements 13 through 16, starting a service means applying its configuration. Plugin processes can already be running. On boot, recovery and live changes, follow the [configuration apply order](../../docs/architecture/config/apply-ordering.md#management-and-routing). Preserve the stop and removal steps for address moves.

Thomas, on SSH and BGP:

> the two should be totally unrelated. interface should be first and then ssh and then routing protocol in their order of routing priority for the routing protcols

13. Apply interface configuration first, then SSH independently of BGP.
    Apply routing configuration next, in routing priority order. BGP does
    not own SSH startup, authentication or the lifetime of the listener.

See [the hub startup order](../../docs/architecture/hub-architecture.md#management-before-routing).

## Routing priority, 2026-12-13

Asked whether startup priority follows `rib distance`, Thomas answered
"yes as defined in the configuration file".

14. Among protocols whose prerequisites are ready, apply the configuration with
    the lowest configured `rib distance` first. For omitted distances,
    use the same schema defaults as route selection.

See [the startup order](../../docs/architecture/hub-architecture.md#management-before-routing).

## SSH while VPP is pending, 2026-12-13

Asked whether SSH waits for firewall programming, Thomas answered
"we are creating/created service blocking to not have to worry aboout it start ssh".

15. Start configured SSH after management networking is available. Enforce
    its service access rules from the first connection. Do not wait for
    VPP firewall programming. The VPP link readiness rule still applies.

Thomas confirmed on 2026-12-14 that SSH has no firewall prerequisite on
normal boot or recovery. If the build omits the firewall and the operator
has configured none, start SSH as usual. If a selected plugin fails to
start, the [plugin startup policy](../../internal/component/plugin/server/startup.go)
handles the failure. SSH adds no separate check.

See [hub startup](../../docs/architecture/hub-architecture.md#management-before-routing)
and [VPP firewall readiness](../post-release/features/spec-firewall-vpp-apply-before-connect.md#owner-decisions-2026-11-24).

## Stagger routing starts, 2026-12-13

Thomas asked for a slight stagger of one second per protocol. The aim is
to give the preferred protocol a chance to install its routes in the RIB
before another protocol offers competing routes, reducing replacements.

16. Begin applying the first eligible protocol configuration immediately after
    management configuration. Space subsequent applies one second apart under requirement
    14. Independent protocols may initialize concurrently. Do not wait for a
    route, a peer, convergence or the previous protocol's readiness.

See [hub startup](../../docs/architecture/hub-architecture.md#management-before-routing).

## BGP distance for configuration apply order, 2026-12-14

Because `rib distance` defines separate `ebgp` (default 20) and `ibgp` (default
200) leaves, Thomas chose to order BGP by the lowest peer class configured:

17. Order BGP in the routing configuration apply sequence by `rib distance ebgp`
    (default 20) when the configuration carries any eBGP peer, and by
    `rib distance ibgp` (default 200) when it carries only iBGP peers.

See [hub startup](../../docs/architecture/hub-architecture.md#management-before-routing)
and [configuration apply order](../../docs/architecture/config/apply-ordering.md#management-and-routing).
