# Appliance architecture

Parent: [Architecture Documentation](../README.md)

How a Ze appliance image is built, installed, and updated. Code lives in
`internal/appliance/`, `internal/install/disk/`, and `cmd/ze-installer/`.

| Document | Subject |
|----------|---------|
| [builder.md](builder.md) | `ze appliance` build-host tooling, secrets at rest, the passphrase agent |
| [command-provider.md](command-provider.md) | how the whole surface registers and stays removable |
| [build-artifacts.md](build-artifacts.md) | installer kernel and initrd resolution, cache, doctor checks |
| [kernel-profiles.md](kernel-profiles.md) | the open kernel-profile registry, the verified guarantee, and the driver modules `ze start` loads on the device |
| [installer-initrd.md](installer-initrd.md) | the busybox-free PID 1, and the host-versus-target binary rule |
| [on-device-installer.md](on-device-installer.md) | `ze install disk`, build-side verification, the un-brick path, and the decisions that bind every Ze installer: the A/B layout, an update that keeps the persistent partition, no reformat the operator was not told of |
| [iso-installer.md](iso-installer.md) | the bootable ISO transport |
| [onie-installer.md](onie-installer.md) | the ONIE installer for whitebox switches (planned): its decisions and what was observed of ONIE and of the two switches |
| [hardware-models.md](hardware-models.md) | the hardware-model input of the builder: its decisions and what was observed of the N100 fixture and of the captured board's unit |
| [release-build.md](release-build.md) | the release build and packaging (planned): upstream packaging, build, archive, signing, and platform facts |
| [gokrazy-build-pins.md](gokrazy-build-pins.md) | why a derived parent instance must carry the builddir |
| [docker-host.md](docker-host.md) | the docker-host image: the second gokrazy instance, the Lima guest boot, the systemctl shim |
| [ota-push.md](ota-push.md) | pushing an image to a running device |
| [self-update.md](self-update.md) | a device pulling its own binary |
| [remote-operations.md](remote-operations.md) | fleet push, config preview, parallel operations |
| [disaster-recovery.md](disaster-recovery.md) | encrypted export and import of a bastion |
| [device-config.md](device-config.md) | Canonical configuration source, and the boot inbox with its one try |

Start with [builder.md](builder.md) for the build host and [installer-initrd.md](installer-initrd.md) for the
install path.

## Build-Tag Split and Field Compatibility

- **`ze_setup` vs `ze_appliance`:** `internal/appliance` is build-host tooling
  blank-imported from `cmd/ze/setup_features_setup.go` behind `ze_setup`, so
  `ze-setup` and `ze-host` (`ze_core ze_setup`) carry `ze appliance ...` while
  ordinary `./ze` does not. `ze_appliance` (`cmd/ze/setup_features_appliance.go`)
  is reserved strictly for on-device runtime features such as `coldplug`.
- **Field-image compatibility:** An image already in the field is a live
  contract. Any change to a `/perm/ze/` path, a ZeFS key written by the image,
  or the gokrazy push protocol must continue working against devices running
  the previous image (see [ota-push.md](ota-push.md)).
<!-- source: cmd/ze/setup_features_setup.go -- internal/appliance blank import -->
<!-- source: cmd/ze/setup_features_appliance.go -- ze_appliance on-device runtime scope -->
