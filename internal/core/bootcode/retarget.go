// Design: docs/architecture/appliance/ota-push.md -- BIOS MBR boot-code sector re-targeting
// Overview: bootcode.go -- package contract and PackerBootStartLBA constant

package bootcode

import (
	"encoding/binary"
	"fmt"
	"math"
)

const (
	// lbaKernelOffset and lbaCmdlineOffset match bootloaderParams in
	// vendor/github.com/gokrazy/internal/mbr/mbr.go Configure.
	lbaKernelOffset  = 432
	lbaCmdlineOffset = 436
)

// Retarget returns a copy of the 440-byte BIOS MBR boot code with its two
// little-endian 32-bit absolute sector fields (kernel LBA at offset 432 and
// command-line LBA at offset 436) shifted forward by shift sectors.
//
// It refuses code whose length is not CodeBytes or a shift that overflows
// either 32-bit sector field.
func Retarget(code []byte, shift uint64) ([]byte, error) {
	if len(code) != CodeBytes {
		return nil, fmt.Errorf("bootcode: expected %d bytes of MBR boot code, got %d", CodeBytes, len(code))
	}
	out := make([]byte, CodeBytes)
	copy(out, code)
	if shift == 0 {
		return out, nil
	}
	for _, field := range []struct {
		name   string
		offset int
	}{
		{name: "kernel LBA", offset: lbaKernelOffset},
		{name: "cmdline LBA", offset: lbaCmdlineOffset},
	} {
		orig := uint64(binary.LittleEndian.Uint32(out[field.offset : field.offset+4]))
		if shift > uint64(math.MaxUint32)-orig {
			return nil, fmt.Errorf("bootcode: %s %d + shift %d overflows uint32", field.name, orig, shift)
		}
		binary.LittleEndian.PutUint32(out[field.offset:field.offset+4], uint32(orig+shift))
	}
	return out, nil
}
