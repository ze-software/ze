# Copied Third-Party Go Packages (`internal/thirdparty`)

Holds small third-party Go packages copied into the repository beside their upstream `LICENSE` files and Ze attribution registrations (`credits.DeclarePresent`), avoiding full module imports where only a small self-contained utility is needed. Go module dependencies live in `go.mod` and `vendor/`, and the attribution registry lives in `internal/core/credits/`.

## Primary design document (read first)

`docs/architecture/third-party-credits.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries and package placement rules |
| `docs/architecture/third-party-credits.md` | Required `credits.DeclarePresent` registration and `LICENSE` sidecar conventions |
| `docs/contributing/dependency-approval.md` | Policy for adding or updating third-party code and licenses |
| `docs/architecture/appliance/iso-installer.md` | Appliance ISO image consumer of the FAT16B writer |
| `ai/rules/architecture.md` | Clean-room and third-party dependency boundaries |

## Packages here

No root Go package; copied third-party packages live in subdirectories:

- `fat` — Copied gokrazy FAT16B filesystem reader and writer with Ze attribution registration (`credits.go`), used for appliance ISO image generation.
