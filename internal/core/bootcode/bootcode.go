// Design: docs/architecture/appliance/ota-push.md -- BIOS MBR boot-code sector re-targeting
// Detail: retarget.go -- shifting the two absolute sector fields in 440-byte boot code

// Package bootcode holds the packer's default boot-partition start sector and
// re-targets the 440 bytes of BIOS MBR boot code by a disk sector shift.
//
// It is a pure-Go core leaf with no registry and no config lifecycle, and it
// imports nothing from github.com/gokrazy/internal (which the Go compiler
// restricts to the github.com/gokrazy/ import subtree). Safe for concurrent
// use: no function holds state.
package bootcode

// CodeBytes is the length of BIOS MBR boot code (bytes 0..439), excluding the
// 4-byte disk signature, 2 reserved bytes, partition records, and 0x55AA trailer.
const CodeBytes = 440

// PackerBootStartLBA is the first sector of the boot partition the gokrazy
// packer writes on an image with no device type override.
// Matched against vendor/github.com/gokrazy/internal/deviceconfig/config.go
// (DefaultBootPartitionStartLBA) by TestBootcodePackerSectorMatchesDeviceconfig.
const PackerBootStartLBA uint64 = 8192
