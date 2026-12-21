// Design: docs/architecture/appliance/on-device-installer.md -- locating root=PARTUUID in the image boot filesystem
// Related: bootcode.go -- default boot-partition start sector and MBR code length

package bootcode

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/thirdparty/fat"
)

// The two files in the appliance boot FAT16B filesystem where gokrazy's
// packer writes root=PARTUUID=<boot-id>/PARTNROFF=1.
const (
	CmdlinePath     = "/cmdline.txt"
	LoaderEntryPath = "/loader/entries/gokrazy.conf"
	// PartUUIDTextLen is the length of a canonical hyphenated GUID string.
	PartUUIDTextLen = 36

	fatMinBytes        = 512
	fatSignatureOffset = 510
	fatSectorSizeOff   = 11
	fatSectorsPerClust = 13
	fatNumFATsOff      = 16
	fatRootEntriesOff  = 17
	fatSectorsPerFAT   = 22
)

// ErrInvalidBootRootArg is returned, wrapped with the file path and reason,
// when a boot filesystem is not a readable FAT16B image or lacks exactly one
// root=PARTUUID=<id>/PARTNROFF=1 argument in either boot command-line file.
var ErrInvalidBootRootArg = errors.New("bootcode: boot filesystem lacks expected root=PARTUUID argument")

// ByteRange locates a byte span inside the boot filesystem image.
type ByteRange struct {
	Offset int64
	Length int64
}

// RootArgLocations holds the exact byte spans of the 36-byte boot partition
// GUID inside /cmdline.txt and /loader/entries/gokrazy.conf.
type RootArgLocations struct {
	Cmdline     ByteRange
	LoaderEntry ByteRange
}

// FormatGPTPartUUID formats an on-disk mixed-endian GPT partition GUID as the
// lowercase canonical hyphenated string gokrazy's packer writes into
// root=PARTUUID=<id>/PARTNROFF=1.
func FormatGPTPartUUID(guid [16]byte) string {
	var raw [16]byte
	binary.BigEndian.PutUint32(raw[0:4], binary.LittleEndian.Uint32(guid[0:4]))
	binary.BigEndian.PutUint16(raw[4:6], binary.LittleEndian.Uint16(guid[4:6]))
	binary.BigEndian.PutUint16(raw[6:8], binary.LittleEndian.Uint16(guid[6:8]))
	copy(raw[8:16], guid[8:16])

	var encoded [32]byte
	hex.Encode(encoded[:], raw[:])

	var out [PartUUIDTextLen]byte
	copy(out[0:8], encoded[0:8])
	out[8] = '-'
	copy(out[9:13], encoded[8:12])
	out[13] = '-'
	copy(out[14:18], encoded[12:16])
	out[18] = '-'
	copy(out[19:23], encoded[16:20])
	out[23] = '-'
	copy(out[24:36], encoded[20:32])
	return string(out[:])
}

// FindRootArgs locates the unique boot partition ID inside the root=PARTUUID
// argument of /cmdline.txt and /loader/entries/gokrazy.conf in bootFS.
//
// Both files must exist in a valid FAT16B filesystem, each must hold exactly
// one root= token equal to root=PARTUUID=<FormatGPTPartUUID(bootGUID)>/PARTNROFF=1
// (inside an options line for the loader entry), and both byte ranges must lie
// strictly inside the file extents and bootFS.
func FindRootArgs(bootFS []byte, bootGUID [16]byte) (RootArgLocations, error) {
	if err := checkFATHeader(bootFS); err != nil {
		return RootArgLocations{}, err
	}
	reader, err := fat.NewReader(bytes.NewReader(bootFS))
	if err != nil {
		return RootArgLocations{}, fmt.Errorf("%w: open FAT filesystem: %w", ErrInvalidBootRootArg, err)
	}
	wantID := FormatGPTPartUUID(bootGUID)
	wantArg := "root=PARTUUID=" + wantID + "/PARTNROFF=1"

	cmdlineRange, err := findFileRootArg(reader, bootFS, CmdlinePath, wantArg, false)
	if err != nil {
		return RootArgLocations{}, err
	}
	loaderRange, err := findFileRootArg(reader, bootFS, LoaderEntryPath, wantArg, true)
	if err != nil {
		return RootArgLocations{}, err
	}
	return RootArgLocations{Cmdline: cmdlineRange, LoaderEntry: loaderRange}, nil
}

func checkFATHeader(bootFS []byte) error {
	if len(bootFS) < fatMinBytes {
		return fmt.Errorf("%w: boot partition is %d bytes, below %d", ErrInvalidBootRootArg, len(bootFS), fatMinBytes)
	}
	if bootFS[fatSignatureOffset] != 0x55 {
		return fmt.Errorf("%w: boot partition has no FAT boot signature", ErrInvalidBootRootArg)
	}
	if bootFS[fatSignatureOffset+1] != 0xaa {
		return fmt.Errorf("%w: boot partition has no FAT boot signature", ErrInvalidBootRootArg)
	}
	sectorSize := binary.LittleEndian.Uint16(bootFS[fatSectorSizeOff : fatSectorSizeOff+2])
	if sectorSize == 0 {
		return fmt.Errorf("%w: boot partition has invalid FAT sector size %d", ErrInvalidBootRootArg, sectorSize)
	}
	if sectorSize%512 != 0 {
		return fmt.Errorf("%w: boot partition has invalid FAT sector size %d", ErrInvalidBootRootArg, sectorSize)
	}
	if bootFS[fatSectorsPerClust] == 0 {
		return fmt.Errorf("%w: boot partition has zero sectors per cluster", ErrInvalidBootRootArg)
	}
	if bootFS[fatNumFATsOff] == 0 {
		return fmt.Errorf("%w: boot partition has zero FAT copies", ErrInvalidBootRootArg)
	}
	if binary.LittleEndian.Uint16(bootFS[fatRootEntriesOff:fatRootEntriesOff+2]) == 0 {
		return fmt.Errorf("%w: boot partition has zero root directory entries", ErrInvalidBootRootArg)
	}
	if binary.LittleEndian.Uint16(bootFS[fatSectorsPerFAT:fatSectorsPerFAT+2]) == 0 {
		return fmt.Errorf("%w: boot partition has zero FAT sectors", ErrInvalidBootRootArg)
	}
	return nil
}

func findFileRootArg(reader *fat.Reader, bootFS []byte, path, wantArg string, requireOptionsLine bool) (ByteRange, error) {
	offset, length, err := reader.Extents(path)
	if err != nil {
		return ByteRange{}, fmt.Errorf("%w: %s: %w", ErrInvalidBootRootArg, path, err)
	}
	if offset < 0 {
		return ByteRange{}, fmt.Errorf("%w: %s: extent [%d:%d) lies outside boot partition of %d bytes", ErrInvalidBootRootArg, path, offset, offset+length, len(bootFS))
	}
	if length < 0 {
		return ByteRange{}, fmt.Errorf("%w: %s: extent [%d:%d) lies outside boot partition of %d bytes", ErrInvalidBootRootArg, path, offset, offset+length, len(bootFS))
	}
	if offset > int64(len(bootFS)) {
		return ByteRange{}, fmt.Errorf("%w: %s: extent [%d:%d) lies outside boot partition of %d bytes", ErrInvalidBootRootArg, path, offset, offset+length, len(bootFS))
	}
	if length > int64(len(bootFS))-offset {
		return ByteRange{}, fmt.Errorf("%w: %s: extent [%d:%d) lies outside boot partition of %d bytes", ErrInvalidBootRootArg, path, offset, offset+length, len(bootFS))
	}
	data := bootFS[offset : offset+length]
	var rel int64
	if requireOptionsLine {
		rel, err = findLoaderOptionsRootID(path, data, wantArg)
	} else {
		rel, err = findSingleRootID(path, data, wantArg)
	}
	if err != nil {
		return ByteRange{}, err
	}
	if rel < 0 {
		return ByteRange{}, fmt.Errorf("%w: %s: root ID range lies outside file of %d bytes", ErrInvalidBootRootArg, path, length)
	}
	if rel+PartUUIDTextLen > length {
		return ByteRange{}, fmt.Errorf("%w: %s: root ID range lies outside file of %d bytes", ErrInvalidBootRootArg, path, length)
	}
	return ByteRange{Offset: offset + rel, Length: PartUUIDTextLen}, nil
}

func findLoaderOptionsRootID(path string, data []byte, wantArg string) (int64, error) {
	text := string(data)
	// Reject any root= token outside the options line as well as multiples.
	rootCount := 0
	for _, sp := range tokenSpans(text) {
		if strings.HasPrefix(text[sp.start:sp.end], "root=") {
			rootCount++
		}
	}
	if rootCount == 0 {
		return 0, fmt.Errorf("%w: %s: missing root= argument", ErrInvalidBootRootArg, path)
	}
	if rootCount > 1 {
		return 0, fmt.Errorf("%w: %s: found %d root= arguments, want 1", ErrInvalidBootRootArg, path, rootCount)
	}

	lineStart := 0
	for lineStart <= len(text) {
		relEnd := strings.IndexByte(text[lineStart:], '\n')
		lineEnd := len(text)
		if relEnd >= 0 {
			lineEnd = lineStart + relEnd
		}
		line := text[lineStart:lineEnd]
		if rest, ok := cutOptionsPrefix(line); ok {
			prefixLen := len(line) - len(rest)
			rel, err := findSingleRootID(path, []byte(rest), wantArg)
			if err != nil {
				return 0, err
			}
			return int64(lineStart+prefixLen) + rel, nil
		}
		if relEnd < 0 {
			break
		}
		lineStart = lineEnd + 1
	}
	return 0, fmt.Errorf("%w: %s: missing options line", ErrInvalidBootRootArg, path)
}

func cutOptionsPrefix(line string) (string, bool) {
	if !strings.HasPrefix(line, "options") {
		return "", false
	}
	if len(line) == len("options") {
		return "", false
	}
	if !unicode.IsSpace(rune(line[len("options")])) {
		return "", false
	}
	return line[len("options"):], true
}

func findSingleRootID(path string, data []byte, wantArg string) (int64, error) {
	text := string(data)
	var matches []tokenSpan
	for _, sp := range tokenSpans(text) {
		if strings.HasPrefix(text[sp.start:sp.end], "root=") {
			matches = append(matches, sp)
		}
	}
	if len(matches) == 0 {
		return 0, fmt.Errorf("%w: %s: missing root= argument", ErrInvalidBootRootArg, path)
	}
	if len(matches) > 1 {
		return 0, fmt.Errorf("%w: %s: found %d root= arguments, want 1", ErrInvalidBootRootArg, path, len(matches))
	}
	tok := text[matches[0].start:matches[0].end]
	if tok != wantArg {
		return 0, fmt.Errorf("%w: %s: found %q, want %q", ErrInvalidBootRootArg, path, tok, wantArg)
	}
	const prefix = "root=PARTUUID="
	return int64(matches[0].start + len(prefix)), nil
}

type tokenSpan struct {
	start int
	end   int
}

func tokenSpans(s string) []tokenSpan {
	var spans []tokenSpan
	inTok := false
	start := 0
	for i := range len(s) {
		if isASCIISpace(s[i]) {
			if inTok {
				spans = append(spans, tokenSpan{start: start, end: i})
				inTok = false
			}
			continue
		}
		if !inTok {
			start = i
			inTok = true
		}
	}
	if inTok {
		spans = append(spans, tokenSpan{start: start, end: len(s)})
	}
	return spans
}

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\v' || b == '\f'
}
