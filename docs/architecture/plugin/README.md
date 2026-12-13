# Plugin Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for plugin component boundaries, compile-time feature gates, plugin relationships, and show enrichers.

| Document | Summary |
|----------|---------|
| [component-boundaries.md](component-boundaries.md) | Four interfaces separating plugin lifecycle, bus dispatch, RPCs, and startup |
| [feature-gates.md](feature-gates.md) | Declaring, wiring, and proving `ze_<feature>` compile-time feature gates |
| [plugin-relationships.md](plugin-relationships.md) | Ownership, dependencies, and bus communication map across Ze plugins |
| [plugin-system.md](plugin-system.md) | Plugin registration fields, engine handling, and daemon integration reference |
| [rib-storage-design.md](rib-storage-design.md) | Historical API-program RIB storage design reference |
| [show-enrichers.md](show-enrichers.md) | External plugin and web surfaces built on the show enricher registry |
