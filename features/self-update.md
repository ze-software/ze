# Self-Update

## Meta

| Field | Value |
|-------|-------|
| Name | Self-Update |
| Kind | daemon |
| Scope | complete |
| Level | experimental |
| Components | internal/component/config/system, internal/plugins/update-cmd, internal/plugins/update-cmd/cmd/serve.go |
| Real-path tests | test/ui/update-serve.ci, test/ui/update-serve-daemon.ci, test/ui/update-serve-requires-statement.ci, test/ui/doctor-update-unverified.ci, test/plugin/self-update-signed-download.ci, test/plugin/self-update-unsigned-refused.ci, test/plugin/self-update-wrong-key-refused.ci, test/plugin/self-update-downgrade-refused.ci, test/appliance/build-writes-signed-statement.ci |
| Docs | docs/guide/self-update.md |
| Doc review | 2026-12-03: Verified signed manifest verification in internal/component/config/system/update_verify.go, trusted-key config, update serve sidecar enforcement, and gokrazy OTA verification against docs/guide/self-update.md and docs/architecture/appliance/self-update.md. |
| Defect review | 2026-12-03: closed: spec-selfupdate-manifest-authenticity (OpenSSH ssh-ed25519 SSHSIG verification enforced across daemon self-update, update serve, and gokrazy appliance OTA push; official release statement publication moved to plan/release/delivery/spec-release-build.md) |
| Extra criteria | supported: functional tests for check and download and apply and rollback = none yet; supported: gokrazy A/B update proof = none yet |

## Description

Platform-aware update backend. Normal Linux uses Ze self-update or passive version checking with OpenSSH `ssh-ed25519` SSHSIG signed manifest verification (`trusted-key` replacing compiled-in release keys), exact signed-size and SHA-256 verified download, re-hash before staging, atomic binary replacement via rename, `.prev` hard-link rollback, deterministic spread scheduling (FNV-1a per device+version), maintenance windows, server-side pause, and persisted update history. Gokrazy appliances report `backend: gokrazy-ab` through the gokrazy backend (probing `/update/features` including `ze-signed`) and keep the manual `update system firmware {check,download,apply,restart,rollback}` command family wired; unsupported operations report that system image updates are managed by gokrazy. Minimal (no-tag) builds return an explicit `self-update unavailable in minimal build` response. `ze update serve` standalone server serves signed `.statement` and `.statement.sig` sidecars beside the binary and refuses to start without them. Config: `system { update-check { trusted-key "ssh-ed25519 ..."; auto-apply true; spread 1800; maintenance-window { start 02:00; end 06:00 }; restart { time 03:00 } } }`. <!-- source: internal/component/config/system/backend.go -- UpdateBackend interface and active backend --> <!-- source: internal/component/config/system/backend_ze_distro.go -- zeBackend delegates to UpdateChecker/selfUpdater --> <!-- source: internal/component/config/system/backend_ze_appliance.go -- stripped backend unsupported status --> <!-- source: internal/component/config/system/backend_gokrazy.go -- gokrazyBackend status and unsupported operations --> <!-- source: internal/component/config/system/update_verify.go -- shared signed manifest verifier --> <!-- source: internal/plugins/update-cmd/cmd/serve.go -- standalone update server with signed manifest --> <!-- source: gokrazy/ze/config.json -- PackageConfig.GoBuildTags --> <!-- source: internal/plugins/update-cmd/cmd/firmware.go -- update system firmware CLI handlers --> <!-- source: internal/component/cmd/update/yang/register.go -- update schema registration -->
