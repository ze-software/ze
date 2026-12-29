# PXE staging and the iPXE chainload

`ze install remote` stages the installer kernel and initrd under
`<pxe-dir>/boot` and the iPXE files under `<pxe-dir>/tftp`. The operator
supplies the boot files. The image server generates the boot script.
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts, validateStaging, pxeDirs -->
<!-- source: internal/plugins/imageserver/handler.go -- serveBootIPXE, latestImage -->

## Before the servers start

For each of `ipxe.pxe` and `ipxe.efi`, a staged file takes precedence.
For a missing file, Ze uses `--ipxe-dir` or looks for `third_party/ipxe`
above the executable directory. Ze checks both inputs before copying
either. The source can change during staging, so Ze checks each temporary
copy before renaming it. The rename preserves an existing file. Ze then
checks both files in the TFTP directory.
<!-- source: internal/plugins/provision/staging.go -- locateIPXEDir, stageArtifacts, stageIPXE, validateStaging -->
<!-- source: internal/plugins/provision/main.go -- Run -->

An iPXE source can point to a file in another build directory because
Ze copies the bytes. A staged link must resolve inside the TFTP root.
Otherwise TFTP will refuse the request even if the target is a valid image.
<!-- source: internal/plugins/provision/staging.go -- validateStagedIPXE, stageIPXE -->
<!-- source: internal/plugins/tftpserver/handler.go -- resolvePath -->

The checks catch the repository placeholders. Each image must be a regular
file of at least 4096 bytes. The EFI header must start with `MZ`. Ze refuses
a BIOS header that contains only text and padding. These checks cannot
determine whether the firmware will boot an image.
<!-- source: internal/plugins/provision/staging.go -- validateIPXEBinary -->

After staging, Ze reads the target password from standard input. It disables
terminal echo for the read. Only the bcrypt hash enters the configuration
that Ze pipes to the child. The bootstrap database uses that hash for SSH
and local login. The installer keeps any existing store or seed database
instead of downloading the bootstrap database. The rescue token remains independent.
<!-- source: internal/plugins/provision/password.go -- readPasswordLine, hashPassword -->
<!-- source: internal/plugins/provision/main.go -- Run, generateConfig, forkAndServe -->
<!-- source: internal/plugins/imageserver/handler.go -- buildZefsDB -->
<!-- source: internal/install/disk/system.go -- injectDB -->

## The two-stage path

The firmware ROM and iPXE are different clients and get different answers:

| Client | Answer |
|--------|--------|
| PXE firmware ROM | the TFTP boot file, which is the iPXE binary |
| iPXE | the HTTP boot-script URL |
<!-- source: internal/plugins/dhcpserver/handler.go -- isIPXE, appendPXEOptions -->

The DHCP server checks whether the user-class option starts with `iPXE`.
This also accepts a version string after the prefix.
<!-- source: internal/plugins/dhcpserver/handler.go -- isIPXE -->

## Decisions

- **The boot script is a dynamic HTTP endpoint**, not a file written at staging
  time. It is always right, because it reads the live address and port. A static
  file goes stale the moment the server address changes.
- **A static `boot.ipxe` in the boot directory overrides the dynamic one**, so
  an operator can customize the script without changing Ze.
- **Staging stays offline.** Prepare [both iPXE files](../../guide/ze-install.md#ipxe-boot-files)
  before starting an install. Ze never downloads them.
  <!-- source: internal/plugins/provision/staging.go -- stageArtifacts -->
- **An empty boot-script URL stays backward compatible.** A deployment with a
  custom-embedded iPXE keeps working, so the field is not made mandatory when
  PXE is enabled.
- **Staging directories travel in a config struct, not in package-level
  overrides.** Package-level overrides race when tests run in parallel.
- The boot script picks the lexicographically last image file, which is the
  latest by the timestamp naming convention.

## Trap

**The QEMU test booted the kernel directly and skipped the iPXE chain
entirely.** The missing kernel command line in the real PXE path was therefore
never exercised, and physical machines failed at install time with the server
address unset. A provisioning test that bypasses the bootloader proves the
kernel boots, and proves nothing about the chain that is supposed to launch it.

The mux constructor takes the bind address, so any future caller has to supply
it. That signature is what makes the dynamic script correct.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| At `171c10d1f0`, both `third_party/ipxe` boot files held 28 bytes of placeholder text. The staging code checked only file type before copying and only existence before serving. | 171c10d1f0 | verified: checked both file lengths and contents and read stageArtifacts and validateStaging | 2026-12-28 |
| At `171c10d1f0`, `ze install remote` required the administrator password as a command argument. The child already took the generated configuration over a pipe with a bcrypt hash. | 171c10d1f0 | verified: traced install.Register, parseFlags, Run, generateConfig and forkAndServe | 2026-12-28 |
| `buildZefsDB` writes the supplied password hash to both the SSH and local administrator keys in the installation database. | internal/plugins/imageserver/handler.go buildZefsDB | verified: read the four credential entries and the writes to the store | 2026-12-28 |

## Related

- `dhcp-server.md` for the option handling
- `image-server.md` for the endpoint that serves the script
- `tftp-server.md` for the first stage
- `../appliance/iso-installer.md` for the offline alternative to PXE
