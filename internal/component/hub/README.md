# Hub Schema (`internal/component/hub`)

Owns the hub configuration YANG schema module (`ze-hub-conf.yang`) and its generated registration under `yang/`. The standalone multi-process orchestrator previously in this directory was removed on 2026-08-12; daemon startup, plugin orchestration, reload, and service wiring now live in `cmd/ze/hub/`, `internal/component/engine/`, and `internal/component/plugin/`.

## Primary design document (read first)

- `docs/architecture/hub-architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and YANG schema contracts |
| `ai/doors/hub-engine.md` | Live daemon startup, reload path, and why only `ze-hub-conf.yang` remains here |
| `ai/digests/hub-engine.md` | Step-by-step boot, reload, managed, and shutdown flow in `cmd/ze/hub` |
| `docs/architecture/plugin-manager-wiring.md` | How `PluginManager` and `plugin/server` wire plugins inside the daemon |
| `docs/architecture/plugin/component-boundaries.md` | Component and subsystem interface boundaries (`pkg/ze`) |
| `docs/architecture/config/yang-config-design.md` | YANG schema compilation, module registration, and config tree binding |
| `ai/rules/config.md` | Rules for modifying YANG schema modules and help texts |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `yang` | Embeds and registers the `ze-hub-conf.yang` hub configuration schema module |
