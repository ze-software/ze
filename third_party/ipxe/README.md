# iPXE Binaries

The two files in this directory are 28-byte text placeholders.
`ze install remote` refuses them before it starts the servers.
Supply both boot files for a new installation.
<!-- source: internal/plugins/provision/staging.go -- stageArtifacts, validateStaging, validateIPXEBinary -->

## Files

| File | Architecture | Purpose |
|------|-------------|---------|
| `ipxe.pxe` | x86 BIOS | Legacy BIOS PXE chainloader |
| `ipxe.efi` | x86_64 UEFI | UEFI PXE chainloader |

## Building from Source

Use a separate directory for the iPXE checkout. Build both x86 images.

    git clone https://github.com/ipxe/ipxe.git && cd ipxe/src && make bin/ipxe.pxe && make bin-x86_64-efi/ipxe.efi
    mkdir -p ipxe-boot
    cp bin/ipxe.pxe bin-x86_64-efi/ipxe.efi ipxe-boot/

Give the absolute path of the resulting `ipxe-boot` directory to
`--ipxe-dir`. No embedded script is required. DHCP directs iPXE to
the image server, which generates `boot.ipxe`.
<!-- source: internal/plugins/provision/main.go -- Run, generateConfig -->
<!-- source: internal/plugins/imageserver/handler.go -- serveBootIPXE -->

## Updating

Ze copies only missing files into `<pxe-dir>/tftp` (default
`build/pxe/tftp`). Replace a staged placeholder at the path in the error,
or select a fresh `--pxe-dir`. Record the iPXE commit and build date with
your images.
<!-- source: internal/plugins/provision/staging.go -- pxeDirs, stageArtifacts -->

## ARM64

The build commands above target x86. An ARM64 target needs a bootloader
for its own firmware. The staging checks do not verify CPU compatibility.
<!-- source: internal/plugins/provision/staging.go -- validateIPXEBinary -->
