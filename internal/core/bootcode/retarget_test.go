// Design: docs/architecture/appliance/ota-push.md -- BIOS MBR boot-code sector re-targeting

package bootcode

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func makeSyntheticBootCode(kernelLBA, cmdlineLBA uint32) []byte {
	code := make([]byte, CodeBytes)
	for i := range lbaKernelOffset {
		code[i] = byte(i)
	}
	binary.LittleEndian.PutUint32(code[lbaKernelOffset:lbaCmdlineOffset], kernelLBA)
	binary.LittleEndian.PutUint32(code[lbaCmdlineOffset:CodeBytes], cmdlineLBA)
	return code
}

// VALIDATES: AC-10 of spec-onie-6-relative-runtime: Retarget with a shift of
// zero returns the exact same 440 bytes as input.
// PREVENTS: altering BIOS MBR boot code on whole-disk appliances.
func TestRetargetIsIdentityAtZeroShift(t *testing.T) {
	in := makeSyntheticBootCode(8218, 8220)
	got, err := Retarget(in, 0)
	if err != nil {
		t.Fatalf("Retarget(shift=0): %v", err)
	}
	if !bytes.Equal(got, in) {
		t.Fatalf("Retarget(shift=0) changed boot code bytes")
	}
	if &got[0] == &in[0] {
		t.Fatalf("Retarget(shift=0) aliased caller buffer instead of returning a copy")
	}
}

// VALIDATES: boundary conditions on code length and uint32 sector overflow.
// PREVENTS: truncating/extending the MBR write past byte 439 or wrapping a
// 32-bit kernel/cmdline sector number on large shared disks.
func TestRetargetRefusesBadInputs(t *testing.T) {
	for _, n := range []int{0, 439, 441, 446} {
		if _, err := Retarget(make([]byte, n), 0); err == nil {
			t.Errorf("Retarget(len=%d) succeeded, want refusal", n)
		}
	}

	// Largest valid shift keeping both LBAs within math.MaxUint32 succeeds.
	in := makeSyntheticBootCode(8218, 8225)
	maxShift := uint64(math.MaxUint32) - 8225
	got, err := Retarget(in, maxShift)
	if err != nil {
		t.Fatalf("Retarget(maxShift=%d): %v", maxShift, err)
	}
	if want := uint32(8218 + maxShift); binary.LittleEndian.Uint32(got[lbaKernelOffset:lbaCmdlineOffset]) != want {
		t.Fatalf("kernel LBA = %d, want %d", binary.LittleEndian.Uint32(got[lbaKernelOffset:lbaCmdlineOffset]), want)
	}
	if want := uint32(math.MaxUint32); binary.LittleEndian.Uint32(got[lbaCmdlineOffset:CodeBytes]) != want {
		t.Fatalf("cmdline LBA = %d, want %d", binary.LittleEndian.Uint32(got[lbaCmdlineOffset:CodeBytes]), want)
	}

	// One sector past maxShift overflows uint32 and is refused.
	if _, err := Retarget(in, maxShift+1); err == nil {
		t.Errorf("Retarget(maxShift+1) succeeded, want overflow refusal")
	}
	// Overflow on the kernel LBA field too.
	inHighKernel := makeSyntheticBootCode(8230, 8225)
	if _, err := Retarget(inHighKernel, uint64(math.MaxUint32)-8229); err == nil {
		t.Errorf("Retarget(kernel overflow) succeeded, want overflow refusal")
	}
}

// VALIDATES: A-2 of spec-onie-6-relative-runtime: Retarget agrees with every
// known-answer vector produced by mbr.Configure (testdata/retarget-vectors.txt)
// without importing github.com/gokrazy/internal.
// PREVENTS: drift between Retarget and gokrazy's mbr.Configure bootloader layout.
func TestRetargetMatchesConfigure(t *testing.T) {
	path := filepath.Join("testdata", "retarget-vectors.txt")
	f, err := os.Open(path) //nolint:gosec // checked-in test fixture
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close() //nolint:errcheck // read-only test file
	count := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 6 {
			t.Fatalf("vector line %q has %d fields, want 6", line, len(fields))
		}
		name := fields[0]
		shift, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			t.Fatalf("parse shift for %s: %v", name, err)
		}
		in, err := hex.DecodeString(fields[4])
		if err != nil {
			t.Fatalf("decode input for %s: %v", name, err)
		}
		want, err := hex.DecodeString(fields[5])
		if err != nil {
			t.Fatalf("decode expected for %s: %v", name, err)
		}
		got, err := Retarget(in, shift)
		if err != nil {
			t.Fatalf("Retarget(%s): %v", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("Retarget(%s) mismatch", name)
		}
		count++
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	if count == 0 {
		t.Fatalf("no vectors found in %s", path)
	}
}
