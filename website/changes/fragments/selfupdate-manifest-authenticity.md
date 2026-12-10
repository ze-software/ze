---
spec: selfupdate-manifest-authenticity
topic: Security
feature: self-update
---

## Before

Daemon self-update trusted whichever HTTPS update server answered `version.json`,
because the binary and its SHA-256 checksum came from the same server without a
cryptographic signature. Manual `update system firmware download` and `apply`
proceeded with a warning even when no checksum was present, and `ze update serve`
served an unsigned manifest computed from its running binary. On appliances,
`ze appliance push` treated the image `.sha256` sidecar as optional, and the
gokrazy update endpoints installed any root, boot, or MBR payload sent with the
device update token, while `/divert` and `/uploadtemp/` allowed running unsigned
binaries.

## After

Every self-update path (automatic `auto-apply`, manual `update system firmware
download` and `apply`, and passive `system update-check`) verifies an OpenSSH
`ssh-ed25519` SSHSIG signature over an exact-bytes signed statement before
advertising or downloading a release, with no unverified fallback. Operators can
configure up to 16 `system update-check trusted-key` entries (replacing built-in
release keys), see the verifying key fingerprint in `show system update`, and
receive `doctor-update-no-trusted-key` and `doctor-update-signature-invalid`
diagnostics when keys are absent or verification fails. Held binaries are
re-hashed immediately before staging, releases order by their `YY.WW.DR`
names (ISO week-year, ISO week, ISO weekday, release within the day), and `ze update serve` refuses to start without signed
`.statement` and `.statement.sig` sidecars.

On appliances, `ze appliance init` creates a per-instance Ed25519 image signing
key (managed with `ze appliance key generate|show` and `ze appliance sign
binary|image`, supporting local encrypted keys and SSH agents), `ze appliance
build` signs every image and emits an SPDX 2.3 JSON SBOM, and `ze appliance
push` verifies the statement and partition digests locally before contacting the
device. Built appliance images verify every root, boot, bootonly, and MBR
payload on the device against `/etc/ze/image-signing.pub` and a persisted
monotonic signing-time floor before switching slots, disable `/divert` and
`/uploadtemp/`, and report `doctor-image-verification-inactive` on older images
that do not yet advertise `ze-signed` while still allowing `ze appliance push`
to upgrade them with a warning.

## Corrects

none

## Exposure

Standalone Linux deployments using `system update-check` (automatic, manual, or
check-only) against a compromised or untrusted update server, and gokrazy
appliances where any holder of the device update token or an account granted
`update system firmware apply` could push unverified image payloads or invoke
`/divert` or `/uploadtemp/`. Deployments without `system update-check` enabled
and offline appliances were not exposed.

## Upstream

none

## Asked by

none
