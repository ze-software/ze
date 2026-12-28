// Design: docs/architecture/appliance/builder.md -- root partition size boundary tests.

package appliance

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

// VALIDATES: AC-7 / boundary: root filesystem fits up to exact partition size
// and is refused at partition size + 1 byte, naming both byte counts.
// PREVENTS: gokrazy packing overwriting adjacent partitions with an oversized root.
func TestApplianceBuildRefusesOversizedRoot(t *testing.T) {
	const partBytes = uint64(64 * gptfixture.SectorBytes)
	if err := ValidateRootSize(partBytes, partBytes, "test.img"); err != nil {
		t.Fatalf("ValidateRootSize at exact boundary returned error: %v", err)
	}
	err := ValidateRootSize(partBytes+1, partBytes, "test.img")
	if err == nil {
		t.Fatal("ValidateRootSize at partition+1 succeeded, want refusal")
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
	}
	for _, want := range []string{
		strconv.FormatUint(partBytes+1, 10),
		strconv.FormatUint(partBytes, 10),
	} {
		if !strings.Contains(opErr.Error(), want) {
			t.Errorf("refusal %q missing size %s", opErr.Error(), want)
		}
	}

	// End-to-end synthetic GPT + SquashFS header check.
	imgPath := filepath.Join(t.TempDir(), "root-boundary.img")
	layout := gptfixture.Appliance(8192)
	// Replace partition 2 size check against its actual partition span.
	f, err := os.Create(imgPath) //nolint:gosec // test fixture
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(int64(layout.DiskSectors * gptfixture.SectorBytes)); err != nil { //nolint:gosec // bounded fixture size
		_ = f.Close()
		t.Fatal(err)
	}
	if err := layout.Write(f); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	rootPart := layout.Partitions[rootAPartitionNumber-1]
	actualPartBytes := (rootPart.Last - rootPart.First + 1) * uint64(gptfixture.SectorBytes)
	rootOffset := int64(rootPart.First * gptfixture.SectorBytes) //nolint:gosec // bounded fixture offset

	writeSquashHeader := func(used uint64) {
		t.Helper()
		sb := make([]byte, gptfixture.SectorBytes)
		binary.LittleEndian.PutUint32(sb[:4], squashfsMagic)
		binary.LittleEndian.PutUint64(sb[squashfsBytesUsedOffset:squashfsBytesUsedOffset+8], used)
		if _, err := f.WriteAt(sb, rootOffset); err != nil {
			t.Fatal(err)
		}
	}

	writeSquashHeader(actualPartBytes)
	if err := CheckApplianceRootSize(imgPath); err != nil {
		t.Fatalf("CheckApplianceRootSize at exact boundary failed: %v", err)
	}

	writeSquashHeader(actualPartBytes + 1)
	overErr := CheckApplianceRootSize(imgPath)
	_ = f.Close()
	if overErr == nil {
		t.Fatal("CheckApplianceRootSize accepted oversized synthetic SquashFS root")
	}
	for _, want := range []string{
		strconv.FormatUint(actualPartBytes+1, 10),
		strconv.FormatUint(actualPartBytes, 10),
	} {
		if !strings.Contains(overErr.Error(), want) {
			t.Errorf("oversized root error %q missing size %s", overErr.Error(), want)
		}
	}
}
