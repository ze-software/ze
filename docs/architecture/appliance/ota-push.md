# OTA push through the gokrazy updater

`ze appliance push` reads a built GPT disk image, streams its root filesystem
to the running device's inactive root partition, updates the shared boot
filesystem and boot code, then switches the root partition. It speaks the gokrazy update protocol through the
`github.com/gokrazy/updater` module rather than a raw HTTP PUT.

<!-- source: internal/appliance/cmd_push.go -- runPush, pushOne, doPushUpdater, authTransport -->

**Field-image compatibility contract:** An image already running in the field
is a live contract. Changes to `/perm/ze/` paths, ZeFS keys written by the
image, or the gokrazy push sequence must remain compatible with devices running
the previous image.

## Decisions

| Decision | Reason |
|----------|--------|
| Authentication is injected as an `http.RoundTripper` wrapper | the updater makes its own requests, a feature probe among them. Credentials on the stream call alone would fail the probe |
| TLS verifies against the stored `cert.pem` only | no public authority signed the device certificate, so the system CA pool cannot help. The file holds the device certificate and the appliance root that issued it, and the pool trusts the ISSUER, so a certificate reissued by `ze appliance replace-cert` still verifies. The chain must also meet the RFC 5280 path rules (`loadDeviceTLS`, `docs/architecture/pki/pki-store.md`, "Certification path rules") |
| HTTP basic auth with user `gokrazy` and the stored token as the password | the pinned gokrazy authentication handler requires that username |
| Validate GPT checksums, partition bounds, FAT and SquashFS lengths before contacting the device | a full disk image is not a root filesystem; malformed or truncated input must not start an update |
| Verify `<img>.statement` and `<img>.statement.sig` locally against `secrets/image-signing.pub` and the open image handle before contacting the device | replaces the old optional `.sha256` check on push; unsigned, untrusted, or modified images are refused with zero network requests |
| Probe `/update/features` for `ze-signed` and send `PUT /update/ze-statement` before streaming partitions | verifying devices judge every payload against the signed statement; against pre-spec field devices lacking `ze-signed`, push prints a warning and upgrades them using the existing sequence |
| Stream bounded root, `bootonly`, and MBR boot-code payloads in that order | root goes to the inactive slot; `bootonly` rewrites both command-line files with the running device's active root identity before switch or testboot. Placement's in-place update (`gptdisk.UpdatePlan`, `gptdisk.Perform`, `bootcode.FindRootArgs`) performs the same boot-ID replacement in `/cmdline.txt` and `/loader/entries/gokrazy.conf` before the installed system boots |
| Write only the first 440 MBR bytes | boot code must match the new FAT layout; the target disk signature, partition table, GPT and persistent partition must remain intact. On a relocated shared-disk device the device's `/update/mbr` handler (`signed_update.go` `handleMBR`) re-targets the two 32-bit LBA fields by the boot partition's shift from `deviceconfig.DefaultBootPartitionStartLBA` (8192) after signature verification and writes only the first 440 bytes, keeping bytes 440..511 unchanged and answering the digest of the received signed payload (`internal/core/bootcode` provides the matching re-target helper for install paths). A relocated device takes only images built from this work on |
| Refuse HTTP redirects and bound the update to 30 minutes | update credentials must not travel to a redirected destination, and an unreachable target must not wait forever |
| `--testboot` uses the updater's testboot path rather than switch | the device reverts on its own when the new root fails to boot |
| `--no-reboot` streams and switches without rebooting | batch updates decide their own reboot order. A second push before the reboot is refused at its statement, before any payload is sent (`rebootFirstRefusal`) |
| The device refuses every update request from the moment a switch or testboot starts until it reboots (`signedUpdateVerifier.commitStarted`) | the next boot can already start the root slot an update writes, and `/update/root` writes before it can check the digest. The refusal starts before the boot command line is edited, not on success: the edit covers two files, so one that failed can have changed the next boot. The flag and every write share one mutex, so no request races the commit. It is held in memory, and `/reboot` never reads it |
| During a testboot the device accepts no image statement, so it writes nothing until it reboots (`targetSlotRefusal`) | it runs from the slot an update writes, and the other slot is the one the next boot starts, so neither is free. `/proc/cmdline` still names the slot the kernel started, so `runsFromPartition` compares the device mounted at `/` with the target partition instead, once at start. A comparison that fails refuses too. The check follows the downgrade floor, so an image that was not signed again is refused for its signature first |
| `/update/boot` puts the active root back into the boot command line, as `bootonly` does (`handleBoot`) | the boot image names root slot 2, so on a device that runs from slot 3 the write alone can select the other slot with no switch. Ze's push sends `bootonly`. `/update/boot` is what gokrazy's own `gok update` sends, which sends no statement and is refused |
| Updater errors are mapped back onto the existing protocol-error type | the "unreachable versus protocol error" distinction survives the library change. A refused device certificate is neither, and prints its own cause (`remote-operations.md`) |
| The push itself is an injectable function variable | tests drive the full protocol against a mock, with no device |

<!-- source: third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/signed_update.go -- signedUpdateVerifier, rebootFirstRefusal, targetSlotRefusal, handleBoot, handleCommit -->
<!-- source: third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go -- runsFromPartition, initUpdate -->

The A/B guarantee applies to the root filesystem. The boot filesystem is shared
by both root slots, so an interrupted boot write still requires recovery media.
`--testboot` tests the inactive root before making it permanent; it does not
create a second boot partition. A device whose persistent partition was grown
(at install or with `request system storage grow`) has a GPT table and
persistent partition larger than the pushed image; both survive every OTA push
unchanged because push writes only the inactive root slot, the shared boot
filesystem, and the first 440 MBR bytes. Keep a known-good installer image and a
backup of the appliance's configuration and secrets. Because gokrazy appliances
are immutable and do not run `ze-self-update`, pre-upgrade configuration
validation runs on the bastion before `ze appliance push` (alongside
`--testboot`): run `ZE_VERSION=<release> ze config validate --local
<config-file>` with the target release's `ze` binary so breaking syntax or
validator refusals are caught before rebooting the inactive root slot.
<!-- source: internal/appliance/push_image.go -- readPushImage, readPushPartitions, readPushBoot, readPushRoot -->
<!-- source: internal/appliance/cmd_push.go -- doPushUpdater, refusePushRedirect -->
<!-- source: internal/le/test/qemu/install_ota.go -- executeApplianceOTA -->
<!-- source: internal/component/config/cli/validate_route.go -- judgeConfigWithLocal -->
<!-- source: internal/component/config/system/backend_gokrazy.go -- gokrazyBackend -->

## Trap

The reboot response acknowledges an accepted request before supervised services
stop. Ze can own the management interface, so waiting to send the response until
after Ze stops can leave the client waiting on a connection the device has lost.
The device still completes synchronous service shutdown and unmounts persistent
storage before it performs the power operation. Because `ze appliance push` talks
only to the gokrazy updater and holds no daemon client, the upgrade reboot
reaches `ze` as gokrazy's plain `SIGTERM` to the service process group (with
gokrazy's 100 s `defaultSignalDelay` before `SIGKILL`), not as `request reboot`:
`ze` runs its normal `stop`-kind routing drain (bounded by the 60 s drain
ceiling plus 30 s teardown margin, with external plugins isolated in their own
process group) and then sends BGP Cease 6/2 rather than taking the BGP
graceful-restart path. A successful push reports reboot
acceptance, not a healthy restarted device. Verify management access, the running
version and the retained configuration after restart. The QEMU OTA proof checks
fresh authenticated status and SSH before it reports the updated runtime.
<!-- source: third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/update.go -- powerHandlerWithShutdown -->
<!-- source: cmd/ze/hub/drain.go -- runStopDrain, stopDrainDeadline -->
<!-- source: internal/appliance/cmd_push.go -- doPushUpdater -->
<!-- source: internal/le/test/qemu/install_ota.go -- executeApplianceOTA, await -->


The push mock has to speak the whole protocol, not just the upload: features
(advertising `ze-signed` for verifying devices, or omitting it for pre-spec
transition tests), `PUT /update/ze-statement`, root, bootonly, mbr, switch,
testboot, and reboot. A mock that answers only the stream endpoint passes while
the feature probe or statement upload is broken, because both are separate
requests.
<!-- source: internal/appliance/cmd_push.go -- sendDeviceStatement, featureZeSigned -->
<!-- source: internal/appliance/statement.go -- verifyImageStatement -->

Named image builds put the same update token into gokrazy's prepared `Update`
configuration that `pushOne` reads on the host. TLS material is written to
private temporary files and selected through `Update.UseTLS`, the upstream
consumer's custom certificate path. The prepared configuration and TLS files
have mode `0600` and are removed when the builder returns. Secrets
are not command arguments and the checked-in instance is not changed.
<!-- source: internal/appliance/build_update.go -- readGokUpdate, writeGokUpdate -->
<!-- source: internal/appliance/cmd_build.go -- buildOne, runGokBuild -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| An appliance that has accepted an update refuses another one until it reboots. Asked "Should an appliance that has accepted an update refuse another one until it reboots?", Thomas answered (voice-transcribed): "First question to refuse an update? Yes." | A device that writes to a root slot, the boot partition or the MBR for a further update between an accepted one and the reboot, whichever of switch or testboot accepted it, and an option that skips the refusal. | plan/records/ruling-appliance-update-refused-until-reboot.md | 2026-12-31 |

## Related

- `remote-operations.md` for fleet-wide push and the parallel worker pool
- `self-update.md` for the device pulling its own update instead
