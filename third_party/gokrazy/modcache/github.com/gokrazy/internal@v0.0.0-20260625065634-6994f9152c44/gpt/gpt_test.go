package gpt

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func buildTestGPT(entryArrayLBA uint64, entryCount, entrySize uint32, sig string, entryGUIDs [][16]byte) []byte {
	arrayBytes := int(entryCount) * int(entrySize)
	if entryCount == 0 || entrySize == 0 {
		arrayBytes = 0
	}
	totalSectors := int(entryArrayLBA) + (arrayBytes+gptSectorSize-1)/gptSectorSize
	if totalSectors < 2 {
		totalSectors = 2
	}
	disk := make([]byte, totalSectors*gptSectorSize)
	copy(disk[gptSectorSize:], sig)
	binary.LittleEndian.PutUint64(disk[gptSectorSize+72:gptSectorSize+80], entryArrayLBA)
	binary.LittleEndian.PutUint32(disk[gptSectorSize+80:gptSectorSize+84], entryCount)
	binary.LittleEndian.PutUint32(disk[gptSectorSize+84:gptSectorSize+88], entrySize)
	base := int(entryArrayLBA) * gptSectorSize
	for i, guid := range entryGUIDs {
		if i >= int(entryCount) {
			break
		}
		off := base + i*int(entrySize)
		copy(disk[off+16:off+32], guid[:])
	}
	return disk
}

type countingReader struct {
	r    *bytes.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

func (c *countingReader) Seek(offset int64, whence int) (int64, error) {
	return c.r.Seek(offset, whence)
}

var _ io.ReadSeeker = (*countingReader)(nil)

func TestPartitionUUIDsReadsEveryEntryOfTheHeader(t *testing.T) {
	guids := make([][16]byte, 6)
	var wantPrefix []string
	for i := range guids {
		guids[i][0] = byte(i + 1)
		guids[i][15] = 0xAA
		wantPrefix = append(wantPrefix, GUIDFromBytes(guids[i][:]))
	}
	disk := buildTestGPT(2, 128, gptEntryBytes, "EFI PART", guids)
	got := PartitionUUIDs(bytes.NewReader(disk))
	if len(got) != 128 {
		t.Fatalf("len(PartitionUUIDs) = %d, want 128", len(got))
	}
	if diff := cmp.Diff(wantPrefix, got[:6]); diff != "" {
		t.Fatalf("first 6 partition UUIDs mismatch (-want +got):\n%s", diff)
	}

	// Non-standard entry array LBA (> 2) seeks to the header's sector.
	relocated := buildTestGPT(5, 8, gptEntryBytes, "EFI PART", guids)
	gotReloc := PartitionUUIDs(bytes.NewReader(relocated))
	if len(gotReloc) != 8 {
		t.Fatalf("relocated len(PartitionUUIDs) = %d, want 8", len(gotReloc))
	}
	if diff := cmp.Diff(wantPrefix, gotReloc[:6]); diff != "" {
		t.Fatalf("relocated first 6 partition UUIDs mismatch (-want +got):\n%s", diff)
	}
}

func TestPartitionUUIDsRefusesAnUnboundedHeader(t *testing.T) {
	for _, tc := range []struct {
		name       string
		sig        string
		entryCount uint32
		entrySize  uint32
		arrayLBA   uint64
	}{
		{name: "no signature", sig: "NOPE!!!!", entryCount: 4, entrySize: 128, arrayLBA: 2},
		{name: "entry size 127", sig: "EFI PART", entryCount: 4, entrySize: 127, arrayLBA: 2},
		{name: "entry size 129", sig: "EFI PART", entryCount: 4, entrySize: 129, arrayLBA: 2},
		{name: "entry count 0", sig: "EFI PART", entryCount: 0, entrySize: 128, arrayLBA: 2},
		{name: "entry count 129", sig: "EFI PART", entryCount: 129, entrySize: 128, arrayLBA: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := make([]byte, 4*gptSectorSize)
			copy(disk[gptSectorSize:], tc.sig)
			binary.LittleEndian.PutUint64(disk[gptSectorSize+72:gptSectorSize+80], tc.arrayLBA)
			binary.LittleEndian.PutUint32(disk[gptSectorSize+80:gptSectorSize+84], tc.entryCount)
			binary.LittleEndian.PutUint32(disk[gptSectorSize+84:gptSectorSize+88], tc.entrySize)
			cr := &countingReader{r: bytes.NewReader(disk)}
			if got := PartitionUUIDs(cr); len(got) != 0 {
				t.Fatalf("PartitionUUIDs(%s) = %d entries, want 0", tc.name, len(got))
			}
			if cr.read > 2*gptSectorSize {
				t.Fatalf("PartitionUUIDs(%s) read %d bytes, want <= %d", tc.name, cr.read, 2*gptSectorSize)
			}
		})
	}

	// Last valid boundary: 128 entries of 128 bytes = 16384 bytes read whole.
	disk := buildTestGPT(2, 128, 128, "EFI PART", nil)
	cr := &countingReader{r: bytes.NewReader(disk)}
	got := PartitionUUIDs(cr)
	if len(got) != 128 {
		t.Fatalf("128x128 PartitionUUIDs = %d entries, want 128", len(got))
	}
	if cr.read != 2*gptSectorSize+128*128 {
		t.Fatalf("128x128 read %d bytes, want %d", cr.read, 2*gptSectorSize+128*128)
	}
}

func TestPartitionUUIDs(t *testing.T) {
	f, err := os.Open("testdata/snapshot.gpt.bin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	got := PartitionUUIDs(f)
	want := []string{
		"80687DB2-F3F9-427A-8199-165DB4B50001",
		"80687DB2-F3F9-427A-8199-165DB4B50002",
		"80687DB2-F3F9-427A-8199-165DB4B50003",
		"80687DB2-F3F9-427A-8199-165DB4B50004",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("unexpected partition UUIDs: diff (-want +got):\n%s", diff)
	}
}

func TestGUIDFromBytes(t *testing.T) {
	b := [16]byte{
		162, 160, 208, 235, 229, 185, 51, 68, 135, 192, 104, 182, 183, 38, 153, 199,
	}
	got := GUIDFromBytes(b[:])
	const want = "EBD0A0A2-B9E5-4433-87C0-68B6B72699C7"
	if got != want {
		t.Errorf("GUIDFromBytes(%x) = %q, want %q", b, got, want)
	}
}
