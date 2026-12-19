# Ruling: the `ze_exabgp` gate depends on `ze_bgp`

- **Date:** 2026-12-19
- **Owner:** Thomas Mangin
- **Context:** ExaBGP support exists only to drive Ze's BGP. The bridge (`ze exabgp plugin`) turns a script's announcements and withdrawals into updates on Ze's BGP peers and turns BGP events back into ExaBGP's format, and the migration (`ze exabgp migrate`) converts an ExaBGP configuration into Ze's `bgp { ... }` configuration. Without the BGP engine there are no peers, routes or families for either to act on, so an ExaBGP build without BGP has no meaning. The build tooling did not express this, because it derives a gate dependency only from a package nested inside another gate's directory, and `internal/plugins/exabgp` is not. The case that showed it: migration builds routes through `internal/component/bgp/nlriconfig`, whose family codecs register only under `ze_bgp`, so a `ze_exabgp` build without `ze_bgp` compiled but failed on every FlowSpec, VPLS, EVPN, MUP, MVPN or SR-Policy route, and `nlriconfig` could not be listed under `ze_bgp` without failing `./le arch tier check`.

## Decision

The main session offered two choices: keep `nlriconfig` ungated (as `textparse` is), or make `ze_exabgp` depend on `ze_bgp`. Thomas answered (typed): "ze_exabgp has no choice but to depend on ze_bgp".

## What this requires

1. `ze_exabgp` is a dependent gate of `ze_bgp`: every place that links the ExaBGP plugin or its `ze exabgp` dispatch root requires both tags, so `-tags ze_exabgp` without `ze_bgp` links no ExaBGP code.
2. The dependency is declared once, in the gate manifest, and every reader derives it from there (the plugin-imports generator, `./le arch tier check`, the build-tag tests), never by hand in a second list.
3. `internal/component/bgp/nlriconfig` (and any other BGP package ExaBGP imports untagged) is then listed under `ze_bgp`, and ExaBGP's imports of it count as same-feature importers.
