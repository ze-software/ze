# Spec: first-release-rehearsal

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P2 |
| Subsystem | appliance |
| Release reason | Before cutting the first public Ze release, the production GPG and OpenSSH signing public keys must be committed and the hardware-key signing, scratch GitHub draft/CI-witness/publish, and macOS Homebrew formula rehearsal must pass end to end. |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-03 |

## Task

Complete the operational pre-publication steps deferred when `spec-release-build` closed (owner ruling 2026-12-03: *"we do not want to release package until the first version, happy to have all the infra in place and to allow users to do it themselves via the documentation but we will not release anything yet"*).

All release build, reproducible archive/package generation, signing, verification, CI witness, GitHub draft/publish, and versioned-install runtime code is already implemented and documented in `docs/architecture/appliance/release-build.md` and `docs/contributing/releasing.md`. This spec holds the remaining operational actions that require Thomas's production keys and live external services right before the first public release is cut:

1. **Production GPG public key (`website/release/ze-release.asc`):**
   - Commit the ASCII-armored production GPG release public key at `website/release/ze-release.asc` (currently absent until the first release is ready, so `./le site build` skips key publication and `docs/guide/ze-install.md` notes no prebuilt packages are published yet).
   - Verify `./le site build` publishes `<out>/release/ze-release.asc` with exact bytes matching `website/release/ze-release.asc`.
   - Record the production GPG key fingerprint in `docs/contributing/releasing.md` and update `docs/guide/ze-install.md` / `docs/contributing/releasing.md` once prebuilt packages are published.

2. **Production OpenSSH `ssh-ed25519` release public key (`pkg/updatesig/releasekeys/keys.go`):**
   - Commit the production `ssh-ed25519` public key line in `pkg/updatesig/releasekeys/keys.go` (trusted by default for official `ze-self-update` binary statements when `system update-check trusted-key` is unset) and verify the corresponding private key signs through `ssh-agent` (`SSH_AUTH_SOCK`).

3. **Hardware GPG key signing verification (deferred `A-2` from `spec-release-build`):**
   - Verify that `./le build release build` and `WriteRPMPackage` (`ExecGPGSigner` + `SignChecksums`) sign `checksums.txt.asc` and `.rpm` packages cleanly against Thomas's actual hardware GPG key (pinentry / touch prompt, non-interactive batch compatibility, `gpgv` verification, and Fedora 45 `rpm --import` + `rpm -i`).

4. **End-to-end scratch GitHub repository & macOS Homebrew rehearsal (deferred Phase 13, `F-4`, `F-5` from `spec-release-build`):**
   - Run the full rehearsal against a scratch GitHub repository with GitHub Immutable Releases enabled and a scratch Homebrew tap repository (`draft` -> tag-triggered `.github/workflows/release-rebuild.yml` `contents: read` CI witness -> `publish` hash comparison, release publication, and Contents API `Formula/ze.rb` update -> tap-only retry path).
   - Run `./le build release smoke` on macOS (`brew install` + `ze version` + `ze show version list` + `brew services` + `brew uninstall`) to verify the Homebrew formula and `install-method=homebrew` marker end to end.
   - Settle the three remaining `unverified:` facts in `docs/architecture/appliance/release-build.md` (draft release invisibility to `contents: read`, immutable releases workflow, and Homebrew formula quarantine/`service do` behavior).

## Required Reading

- `docs/architecture/appliance/release-build.md` -- release build architecture, target matrix, signing/comparison contracts, and remaining `unverified:` facts to settle
- `docs/contributing/releasing.md` -- maintainer release runbook and key custody rules
- `docs/guide/ze-install.md` -- operator installation guide to update once first-release packages are published
- `ai/doors/appliance.md` and `ai/doors/le-tooling.md` -- subsystem doors

## Acceptance Criteria

To be expanded when Thomas authorizes the first public release and moves this spec from `skeleton` to `design`.
