# Ruling: the essential services hold the boot, every other service is additional

- **Date:** 2026-11-29
- **Owner:** Thomas Mangin
- **Context:** Two rulings disagreed about a plugin written in the config that fails at boot: `plan/records/ruling-ze-always-starts.md` (ze always starts) and choice A of `plan/records/ruling-optional-plugin-boot-failure.md` (a block the config writes that fails stops ze). The main session recommended that ze always start and leave any failed plugin out.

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
