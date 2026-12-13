# Core Runtime State Store (`internal/core/statestore`)

Declares the leaf-tier `Storage` and `WriteGuard` contracts, shares the daemon's lifetime-owned runtime store handle (`SetStore`, `Read`, `Write`, `Delete`, `List`, `Increment`), and enforces compiled-in per-plugin state key read/write grants (`RegisterPluginKeys`, `RegisterPluginReadKeys`, `PluginKeyOwners`, `PluginList`). Does not implement the live framed-tree or ZeFS blob encodings (`internal/component/config/storage/` and `pkg/zefs/`).

## Primary design document (read first)

`docs/architecture/zefs-format.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/storage-backends.md` | Live framed-tree store, `Storage`/`WriteGuard` lock split, and durable publication rules |
| `docs/architecture/api/process-protocol.md` | Plugin state RPCs, key ownership, and cross-process persistence rules |
| `ai/doors/system.md` | Platform-wide contracts including `pkg/zefs` public key registry and process boundary |
| `ai/doors/core.md` | Core-tier boundaries, `statestore.Put` unwired-store trap, and `fs-persistence` gate |
| `ai/rules/architecture.md` | Mandatory runtime-state persistence through `statestore` and registered `pkg/zefs` keys |

## Packages here

- `internal/core/statestore` — Root package declaring the `Storage`/`WriteGuard` interfaces (`storage.go`), process-shared daemon store accessors and atomic counter increment (`statestore.go`), and compiled plugin key-grant permissions (`permissions.go`).
