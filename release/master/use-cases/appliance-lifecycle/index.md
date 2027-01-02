# Immutable appliance A/B lifecycle and safe rollback

Build a self-contained read-only Ze appliance image on gokrazy, deploy OS updates to the inactive A/B root slot with `--testboot` before committing permanently, protect live configuration changes with timed `commit confirmed` rollback windows, and back up both the live ZeFS store and encrypted bastion state.
<!-- source: internal/appliance/cmd_push.go -- runPush, doPushUpdater -->
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.Run -->

## Role and topology

```text
Operator workstation (./bin/ze-host)                Ze gokrazy appliance (10.12.104.10)
  ├── appliance.json + encrypted DR export        ├── Root slot A (active, read-only)
  ├── HTTPS OTA push (--testboot / permanent) ──► ├── Root slot B (inactive, next image)
  └── SSH config-push + commit confirmed      ──► └── /perm (persistent ZeFS store & certs)
```

## Appliance manifest (`appliance.json`)

Define credentials, management listeners, TLS identity, target device address, and image geometry in one manifest (based on `docs/guide/appliance.md`):
<!-- source: internal/appliance/config.go -- applianceConfig, CredentialsConfig, DeviceConfig, ImageConfig -->

```json
{
    "credentials": { "username": "exa", "admin-enabled": true },
    "ssh":   { "host": "0.0.0.0", "port": "2222" },
    "web":   { "enabled": true, "host": "0.0.0.0", "port": "8080" },
    "tls":   { "cert-name": "router.local", "validity-years": 10 },
    "identity": { "hostname": "ze-prod" },
    "device": { "address": "10.12.104.10", "update-port": 443 },
    "image": { "arch": "amd64", "size-bytes": 2147483648, "kernel-profile": "hardware-kms" }
}
```

## Automatic config archiving on commit

Retain local commit history and ship snapshots to `/perm` or an HTTPS archive endpoint automatically on every commit (based on `docs/guide/config-archive.md`):
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- commit-revisions and archive -->
<!-- source: internal/component/config/archive/archive.go -- ToFile, ToHTTP, ChangeTracker.HasChanged -->

```ze
system {
    host router1;
    domain dc1.example.com;
    name-server 192.0.2.53 {
        source-address auto;
    }
    commit-revisions 20;

    archive local-backup {
        location file:///perm/backups/ze;
        trigger commit;
    }

    archive offsite {
        location https://archive.example.com/configs;
        source-address auto;
        trigger daily;
        on-change true;
        timeout 10s;
        filename "{host}-{date}-{time}";
    }
}
```
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- name-server and source-address -->

*(For writable Linux/systemd hosts rather than read-only gokrazy appliances, Ze also supports `system { update-check { url ...; source-address auto; maintenance-window { ... }; } }` with `update system firmware check|download|apply|restart|rollback`; see the [self-update guide](../../guides/self-update/).)*
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- update-check and maintenance-window -->
<!-- source: internal/plugins/update-cmd/cmd/firmware.go -- handleFirmwareCheck, handleFirmwareDownload, handleFirmwareApply, handleFirmwareRestart, handleFirmwareRollback -->

## Build, A/B testboot, and promote workflow

1. Save the manifest above as `appliance.json`. From the Ze source checkout, build the host driver, select Ze's patched Go tree, then build the disk image, the installer kernel and initrd, and the ISO:

```bash
./le build host-driver
GOROOT="$(./le go stdpatch goroot)"
export GOROOT GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH"
./bin/ze-host appliance init --config appliance.json ze-prod
./bin/ze-host appliance build ze-prod
./bin/ze-host appliance kernel ze-prod
./bin/ze-host appliance initrd
./bin/ze-host appliance iso ze-prod
```

**Warning: installing from this ISO erases the target disk** unless the disk already holds a usable Ze install, which keeps its `/perm`. If the disk holds another operating system or other data, the installer names it and asks before it writes. See [what an install erases](../../guides/ze-install/#what-an-appliance-install-erases). The [appliance guide](../../guides/appliance/) lists the build prerequisites.

To update a running appliance later, run `./bin/ze-host appliance build ze-prod` again and continue with the steps below.
<!-- source: internal/appliance/cmd_build.go -- runBuild, buildOne -->
<!-- source: internal/appliance/cmd_iso.go -- runIso -->

2. Take a live ZeFS backup on the appliance before upgrading:

```text
request data backup path /perm/ze/pre-upgrade.zefs
```

3. Push the new image to the inactive root slot as a one-shot testboot (a subsequent reboot falls back to the previous root slot automatically):

```bash
./bin/ze-host appliance push --testboot ze-prod
```

4. Verify health and running version over SSH before making the new slot permanent:

```text
show version | extensive
show host | platform
show doctor
show config running
```

5. Install the tested image permanently. There is no command that promotes the tested slot in place: you push the same image again without `--testboot`. The device refuses a signature it has already accepted, so sign the image again first. Reboot the appliance before the push. During the test boot it runs from the slot that the push writes, so it refuses every update until it reboots:

```bash
ssh -p 2222 exa@10.12.104.10 "request reboot"
./bin/ze-host appliance sign image ze-prod ~/.config/ze/appliances/ze-prod/ze-YYYYMMDD-HHMMSS.img
./bin/ze-host appliance push --image ze-YYYYMMDD-HHMMSS.img ze-prod
```

Use the file name of the image you tested, and wait for the appliance to answer again before the push. If you skip this step, the next reboot returns to the previous image.
<!-- source: internal/appliance/cmd_sign.go -- runSignImage -->
<!-- source: internal/appliance/statement.go -- writeImageStatement -->
<!-- source: third_party/gokrazy/patches/signed-update.patch -- targetSlotRefusal, runsFromPartition -->

## Safe live config changes (`commit confirmed`)

In the SSH or web configuration editor, bare `commit` is refused. Use `commit confirmed <seconds>` (1 to 3600 seconds) so a bad change that locks out management reverts automatically when the timer expires:
<!-- source: internal/component/cli/contract/commit.go -- ParseCommit, CommitConfirmedSecondsMin, CommitConfirmedSecondsMax -->
<!-- source: internal/component/config/confirm/confirm.go -- Window.Confirmed, Window.Accept, Window.Abort -->

```text
commit verify
commit confirmed 120
# Verify connectivity and routing, then confirm permanently:
commit accept
# Or revert immediately:
commit abort
```

If you work in `ze cli` or `ze ssh`, `commit monitored 120` can watch the connection for you. Ze rolls the change back when your session no longer answers or a new SSH login does not work, and keeps it when both held for the 120 seconds, with no `commit accept`. It checks your own access and nothing else, so test routing yourself before the time ends, and type `commit abort` if it is wrong. Ze refuses the command from another SSH client, such as OpenSSH, and in the web editor. It also cannot work with a one-time password, because your client logs in twice. See [Commit Monitored](../../guides/config-editor/#commit-monitored) for the time it needs and its other limits.
<!-- source: internal/component/config/confirm/monitored.go -- Window.Monitored -->
<!-- source: internal/component/ssh/heartbeat_admit.go -- monitoredSession.Admit, refusePeriod -->

To restore a previous store snapshot on the running appliance:
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataBackup, handleDataRestore -->

```text
request data restore path /perm/ze/pre-upgrade.zefs config
# Or replace the full store (clean shutdown + restart):
request data restore path /perm/ze/pre-upgrade.zefs full
```

For workstation disaster recovery of the appliance credentials and manifest, export an Argon2id + XChaCha20-Poly1305 encrypted bundle:
<!-- source: internal/appliance/crypto.go -- DeriveKey, Encrypt -->
<!-- source: internal/appliance/cmd_export.go -- exportAppliance; internal/appliance/cmd_import.go -- importArchive -->

```bash
./bin/ze-host appliance export ze-prod
# Restore on another workstation:
./bin/ze-host appliance import ze-prod.ze.enc
```

## Lab evidence

- **Real gokrazy A/B OTA in QEMU (image build, HTTPS push, reboot, version check, `/perm` persistence):** `./le test qemu appliance-ota` (`internal/le/test/qemu/install_ota.go`)
- **SSH `config-push` + reboot persistence in QEMU:** `./le test qemu appliance-config` (`internal/le/test/qemu/install_config_push.go`)
- **Appliance functional tests:** `./le test functional appliance` (`test/appliance/`)
- **Commit-confirmed timeout, accept, abort, disconnect, and restart tests:** `./le test bgp plugin --pattern session-editor-commit-confirmed` (`test/plugin/session-editor-commit-confirmed-*.ci`)
- **Commit-monitored tests in QEMU, each over real SSH between network namespaces (a route change that cuts the operator off, a blocked new login, a change that is kept, a daemon that is killed):** `./le test qemu ci test test/plugin/commit-monitored-route-loss.ci`, and the same command for each other `test/plugin/commit-monitored-*.ci`
- **Live and offline backup/restore tests:** `test/plugin/data-backup.ci`, `test/plugin/data-backup-live.ci`, `test/plugin/data-backup-refused-live.ci`

## Current limits

- **Shared boot partition and persistent `/perm`:** Gokrazy maintains two root slots, while the boot partition is shared and `/perm` persists across root-slot rollbacks. Rolling back a `--testboot` image does not revert config edits saved in `/perm`.
- **Operator verification required on `--testboot` and `config-push`:** Neither `--testboot` nor `./bin/ze-host appliance config-push` runs automatic routing health checks; operators verify SSH and routing state before promoting.
- **No external shell plugins on gokrazy:** Read-only gokrazy images have no `/bin/sh` or `PATH`, so only built-in internal plugins run on the appliance. The one shell in the image is an emergency shell on the serial console, after a login.
- **Separate backups for workstation vs. live store:** `./bin/ze-host appliance export` backs up the bastion manifest and keys, not disk images or the appliance's live ZeFS database (keep `request data backup` separately).
- **`update system firmware` is Linux/systemd only:** Self-update is not supported on read-only gokrazy filesystems; use `./bin/ze-host appliance push`.
<!-- source: internal/appliance/cmd_config_push.go -- configPushOne -->
<!-- source: internal/component/config/system/backend_gokrazy.go -- gokrazyBackend.Apply -->
<!-- source: cmd/ze/login.go -- loginMain -->

## Related guides

- [Appliance guide](../../guides/appliance/)
- [Appliance install lab](../../labs/appliance-install/)
- [Config editor guide](../../guides/config-editor/)
- [Config archive guide](../../guides/config-archive/)
- [Self-update guide](../../guides/self-update/)
