# Update Signatures (pkg/updatesig)

Owns the public OpenSSH `SSHSIG` signing and verification library for Ze binary and appliance image update statements (ECDSA P-384, Ed25519, RSA, and ML-DSA-87) along with the compiled-in official release public keys (`releasekeys`). Does not own the update transport, download, or atomic apply workflow (`internal/appliance/`, `internal/plugins/update-cmd/`).

## Primary design document (read first)

- `docs/architecture/appliance/self-update.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Public `pkg/` contract rules (signatures and statement schemas are verified by deployed devices) |
| `docs/architecture/appliance/ota-push.md` | Fleet OTA update push and image verification flow |
| `docs/architecture/appliance/release-build.md` | Release artifact signing and distribution pipeline |
| `ai/rules/go-standards.md` | Go coding standards and error handling |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | OpenSSH `SSHSIG` signature creation and verification, plus signed binary and appliance image update statement schemas |
| `releasekeys` | Compiled-in official Ze release public keys used when no operator `trusted-key` is configured |
