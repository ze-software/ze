# Ruling: the `ze_exabgp` gate depends on `ze_bgp`

- **Date:** 2026-12-19
- **Owner:** Thomas Mangin
- **Context:** ExaBGP migration (`internal/exabgp/migration`) builds configured BGP routes through `internal/component/bgp/nlriconfig`, and the NLRI family codecs it needs register only from the `ze_bgp` composition root. A build with `ze_exabgp` and without `ze_bgp` compiled, but failed at run time on every FlowSpec, VPLS, EVPN, MUP, MVPN or SR-Policy route. Because `internal/exabgp` imports `nlriconfig` untagged, `nlriconfig` could not be listed under `ze_bgp` in `feature-gates.txt` without failing `./le arch tier check`.

## Decision

The main session offered two choices: keep `nlriconfig` ungated (as `textparse` is), or make `ze_exabgp` depend on `ze_bgp`. Thomas answered (typed): "ze_exabgp has no choice but to depend on ze_bgp".

## What this requires

1. `ze_exabgp` is a dependent gate of `ze_bgp`: every place that links the ExaBGP plugin or its `ze exabgp` dispatch root requires both tags, so `-tags ze_exabgp` without `ze_bgp` links no ExaBGP code.
2. The dependency is declared once, in the gate manifest, and every reader derives it from there (the plugin-imports generator, `./le arch tier check`, the build-tag tests), never by hand in a second list.
3. `internal/component/bgp/nlriconfig` (and any other BGP package ExaBGP imports untagged) is then listed under `ze_bgp`, and ExaBGP's imports of it count as same-feature importers.
