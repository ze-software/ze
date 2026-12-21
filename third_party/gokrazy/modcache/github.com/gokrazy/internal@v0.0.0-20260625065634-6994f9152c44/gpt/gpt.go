// Package gpt provides a minimal reader for partition tables in GPT (GUID
// partition tables) format, just enough for the rootdev package to match block
// devices to root=PARTUUID= kernel parameters.
package gpt

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

const gptSectorSize = 512

// Matched against internal/core/gptdisk/gptdisk.go (entryBytes, entryCountMax)
// by TestGokrazyInternalGPTLimitsMatchGptdisk.
const (
	gptEntryBytes    = 128
	gptEntryCountMax = 128
)

type PartitionEntry struct {
	TypeGUID   [16]byte
	GUID       [16]byte
	FirstLBA   uint64
	LastLBA    uint64
	Attributes uint64
	Name       [72]byte
}

func readPartitionEntries(r io.Reader) ([]PartitionEntry, error) {
	// 512 bytes MBR + 512 bytes primary GPT header.
	var head [2 * gptSectorSize]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	hdr := head[gptSectorSize:]
	if !bytes.Equal(hdr[0:8], []byte("EFI PART")) {
		return nil, nil
	}
	entryArrayLBA := binary.LittleEndian.Uint64(hdr[72:80])
	entryCount := binary.LittleEndian.Uint32(hdr[80:84])
	entrySize := binary.LittleEndian.Uint32(hdr[84:88])
	if entrySize != gptEntryBytes || entryCount == 0 || entryCount > gptEntryCountMax || entryArrayLBA < 2 {
		return nil, nil
	}
	if entryArrayLBA > 2 {
		rs, ok := r.(io.ReadSeeker)
		if !ok || entryArrayLBA > math.MaxInt64/gptSectorSize {
			return nil, nil
		}
		if _, err := rs.Seek(int64(entryArrayLBA*gptSectorSize), io.SeekStart); err != nil {
			return nil, err
		}
	}

	entriesBuf := make([]byte, int(entryCount)*gptEntryBytes)
	n, err := io.ReadFull(r, entriesBuf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	count := n / gptEntryBytes
	parts := make([]PartitionEntry, count)
	rd := bytes.NewReader(entriesBuf[:count*gptEntryBytes])
	for idx := range parts {
		if err := binary.Read(rd, binary.LittleEndian, &parts[idx]); err != nil {
			return nil, err
		}
	}
	return parts, nil
}

// PartitionEntries returns all GPT partition entries on the disk.
func PartitionEntries(r io.Reader) ([]PartitionEntry, error) {
	return readPartitionEntries(r)
}

// PartitionUUIDs returns the ids of all GPT partitions on the disk.
func PartitionUUIDs(r io.Reader) []string {
	parts, err := readPartitionEntries(r)
	if err != nil {
		return nil
	}
	uuids := make([]string, len(parts))
	for idx, part := range parts {
		uuids[idx] = GUIDFromBytes(part.GUID[:])
	}
	return uuids
}

// GUIDFromBytes returns the canonical string representation of the specified
// GUID.
func GUIDFromBytes(b []byte) string {
	// See Intel EFI specification, Appendix A: GUID and Time Formats
	// https://www.intel.de/content/dam/doc/product-specification/efi-v1-10-specification.pdf
	var (
		timeLow                 uint32
		timeMid                 uint16
		timeHighAndVersion      uint16
		clockSeqHighAndReserved uint8
		clockSeqLow             uint8
		node                    [6]byte
	)
	timeLow = binary.LittleEndian.Uint32(b[0:4])
	timeMid = binary.LittleEndian.Uint16(b[4:6])
	timeHighAndVersion = binary.LittleEndian.Uint16(b[6:8])
	clockSeqHighAndReserved = b[8]
	clockSeqLow = b[9]
	copy(node[:], b[10:])
	return fmt.Sprintf("%08X-%04X-%04X-%02X%02X-%012X",
		timeLow,
		timeMid,
		timeHighAndVersion,
		clockSeqHighAndReserved,
		clockSeqLow,
		node)
}
