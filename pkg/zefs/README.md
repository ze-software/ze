# ZeFS Blob Store (pkg/zefs)

Owns the public netcapstring-framed hierarchical blob store (`io/fs.FS` reader plus atomic and in-place writers), key templates, declared value bounds, retained artifact integrity checks, corruption salvage, and centralized runtime state key definitions (`keys.go`). Does not own daemon config tree storage (`internal/component/config/storage/`) or runtime state store service wiring (`internal/core/statestore/`).

## Primary design document (read first)

- `docs/architecture/zefs-format.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Public `pkg/` contract rules and persistent runtime state (`statestore` + `pkg/zefs/keys.go`) requirements |
| `docs/architecture/storage-backends.md` | Live config tree storage, locking, and secure traversal requirements |
| `docs/architecture/api/process-protocol.md` | Persistent runtime state and transaction-scoped restore state reads across plugins |
| `ai/rules/architecture.md` | Atomic publication, state persistence, and error handling rules |
| `ai/rules/go-standards.md` | Go coding standards and invariants |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Netcapstring-framed blob store, hierarchical key tree, key registry (`keys.go`), secure Unix traversal, atomic rename/pwrite writers, and corruption salvage |
