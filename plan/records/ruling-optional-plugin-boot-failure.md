# Ruling: a plugin the config does not name never stops ze at boot

- **Date:** 2026-11-28
- **Owner:** Thomas Mangin
- **Context:** On Linux, the BGP RIB names the connected routes plugin as an optional dependency (`plan/records/ruling-bgp-rib-loads-connected.md`), and connected pulls the interface component. A config with a `bgp { }` block and no `connected { }` block therefore starts plugins the operator never wrote. One failed handshake aborts its whole startup tier, so a failure in one of those plugins would stop ze, and BGP with it.

## Decision

The main session put two choices to him:

- **A:** drop the plugin and start ze without it; `ze doctor` reports it under `doctor-plugin-stopped`. A block the config writes that fails still stops ze.
- **B:** the 2026-08-11 ruling (every plugin failure aborts the start) stands unchanged, and ze exits.

His answer, as typed: "a".

## What this requires

1. At boot, a plugin that runs only because an optional dependency edge pulled it (directly, or as a hard dependency of such a plugin) handshakes apart from its tier, and its failure does not stop ze. It is logged and reported by `ze doctor` under `doctor-plugin-stopped`, and the plugin that pulled it runs on.
2. Every other plugin stays required, as the 2026-08-11 ruling says: an endpoint the config writes, the owner of a config section or family the config holds, an external program, and whatever these reach through a hard dependency.
3. A plugin's own declaration still decides: a `fatal` failure policy stops ze.
4. A reload and a compensation keep every plugin required, so a reload that cannot be served stays refused (`plan/records/ruling-ze-always-starts.md`).

## What this narrows

The 2026-08-11 ruling recorded in `plan/learned/DESIGN-HISTORY.md` ("ANY plugin failure aborts the whole startup tier") keeps its force for every plugin the config names. It no longer covers a plugin the config does not name.
