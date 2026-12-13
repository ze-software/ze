# Resolve Commands (`internal/plugins/resolve-cmd`)

Owns the YANG command schema (`ze-resolve-cmd.yang`) for DNS, Team Cymru ASN, PeeringDB, IRR, and RIR lookup, cache inspection, and cache-clearing commands (`resolve`, `show dns`, `show resolve rir`, `update resolve rir`, and `clear {dns,peeringdb,irr,cymru} cache`). Does not implement the RPC handlers or resolver clients (`internal/component/resolve/`).

## Primary design document (read first)

- `docs/architecture/resolve.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, YANG schema, and single command registry contracts |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership boundaries, and command gates |
| `docs/architecture/command-ownership.md` | Ownership split between command YANG schemas and component handlers |
| `docs/architecture/api/commands.md` | Command registry, YANG RPC contracts, and answer shapes |
| `docs/architecture/config/yang-config-design.md` | YANG schema modeling and compilation rules |
| `internal/component/resolve/README.md` | Companion component owning the resolver clients and RPC handlers |
| `ai/patterns/cli-command.md` | Layout and registration pattern for CLI commands |
| `ai/rules/plugins.md` | Plugin self-containment and command ownership obligations |

## Packages here

- `yang` -- Embeds and registers the compiled `ze-resolve-cmd` YANG command schema module.
