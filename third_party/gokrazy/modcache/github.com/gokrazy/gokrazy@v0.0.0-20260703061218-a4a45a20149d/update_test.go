package gokrazy

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gokrazy/internal/deviceconfig"
	"github.com/gokrazy/internal/gpt"
	"github.com/gokrazy/internal/mbr"
	"ze.invalid/updatesig"
)

type retargetVector struct {
	name       string
	vmlinuzLBA uint32
	cmdlineLBA uint32
	shift      uint64
	inputHex   string
	expectHex  string
}

func parseRetargetVectors(t *testing.T, path string) []retargetVector {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	var out []retargetVector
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
		vm, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil {
			t.Fatalf("parse vmlinuzLBA in %q: %v", line, err)
		}
		cmd, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			t.Fatalf("parse cmdlineLBA in %q: %v", line, err)
		}
		shift, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			t.Fatalf("parse shift in %q: %v", line, err)
		}
		out = append(out, retargetVector{
			name:       fields[0],
			vmlinuzLBA: uint32(vm),
			cmdlineLBA: uint32(cmd),
			shift:      shift,
			inputHex:   fields[4],
			expectHex:  fields[5],
		})
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	if len(out) == 0 {
		t.Fatalf("no vectors found in %s", path)
	}
	return out
}

func TestRetargetVectorsAreWhatConfigureReturns(t *testing.T) {
	vectors := parseRetargetVectors(t, filepath.Join("testdata", "retarget-vectors.txt"))
	for _, v := range vectors {
		t.Run(v.name, func(t *testing.T) {
			inFull := mbr.Configure(v.vmlinuzLBA, v.cmdlineLBA, 0)
			wantFull := mbr.Configure(uint32(uint64(v.vmlinuzLBA)+v.shift), uint32(uint64(v.cmdlineLBA)+v.shift), 0)
			inHex := hex.EncodeToString(inFull[:mbrBootCodeBytes])
			wantHex := hex.EncodeToString(wantFull[:mbrBootCodeBytes])
			if v.inputHex != inHex || v.expectHex != wantHex {
				t.Fatalf("vector mismatch for %s; Configure gives:\n%s %d %d %d %s %s",
					v.name, v.name, v.vmlinuzLBA, v.cmdlineLBA, v.shift, inHex, wantHex)
			}
			got, err := retargetMBRCode(inFull[:mbrBootCodeBytes], v.shift)
			if err != nil {
				t.Fatalf("retargetMBRCode: %v", err)
			}
			if !bytes.Equal(got, wantFull[:mbrBootCodeBytes]) {
				t.Fatalf("retargetMBRCode output mismatch for %s", v.name)
			}
		})
	}
	overflowSample := mbr.Configure(8218, 8225, 0)
	if _, err := retargetMBRCode(overflowSample[:mbrBootCodeBytes], uint64(math.MaxUint32)-8224); err == nil {
		t.Fatal("retargetMBRCode accepted overflowing shift")
	}
}

func buildRelocatedTestDisk(t *testing.T, bootEntry int, bootGUID [16]byte, bootFirstLBA uint64) (string, [72]byte) {
	t.Helper()
	const sectorSize = 512
	const entrySize = 128
	const entryCount = 128
	disk := make([]byte, (2+(entryCount*entrySize)/sectorSize)*sectorSize)
	var tail [72]byte
	for i := range tail {
		tail[i] = byte(0xA0 + i)
	}
	copy(disk[mbrBootCodeBytes:sectorSize], tail[:])
	copy(disk[sectorSize:], "EFI PART")
	binary.LittleEndian.PutUint64(disk[sectorSize+72:sectorSize+80], 2)
	binary.LittleEndian.PutUint32(disk[sectorSize+80:sectorSize+84], entryCount)
	binary.LittleEndian.PutUint32(disk[sectorSize+84:sectorSize+88], entrySize)
	off := 2*sectorSize + (bootEntry-1)*entrySize
	copy(disk[off+16:off+32], bootGUID[:])
	binary.LittleEndian.PutUint64(disk[off+32:off+40], bootFirstLBA)
	binary.LittleEndian.PutUint64(disk[off+40:off+48], bootFirstLBA+2047)
	path := filepath.Join(t.TempDir(), "disk.img")
	if err := os.WriteFile(path, disk, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, tail
}

func TestPushHandlerWritesAtMost440BytesWhenRelocated(t *testing.T) {
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	dir := t.TempDir()
	keysPath := filepath.Join(dir, "image-signing.pub")
	if err := os.WriteFile(keysPath, []byte(pub.AuthorizedKey()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	bootGUID := [16]byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x01}
	bootID := gpt.GUIDFromBytes(bootGUID[:])
	const shift = uint64(262144)
	const vmLBA = uint32(8218)
	const cmdLBA = uint32(8220)
	base := uint64(deviceconfig.DefaultBootPartitionStartLBA)

	for _, tc := range []struct {
		name     string
		bootLBA  uint64
		payLen   int
		wantShft uint64
	}{
		{name: "relocated-446-gok-update", bootLBA: base + shift, payLen: 446, wantShft: shift},
		{name: "relocated-440-ze-push", bootLBA: base + shift, payLen: 440, wantShft: shift},
		{name: "whole-disk-440-unchanged", bootLBA: base, payLen: 440, wantShft: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diskPath, tail := buildRelocatedTestDisk(t, 3, bootGUID, tc.bootLBA)
			raw := mbr.Configure(vmLBA, cmdLBA, 0x12345678)
			payload := raw[:tc.payLen]
			sum := sha256.Sum256(payload)

			_, envBody := buildSignedImageEnvelope(t, priv, updatesig.NamespaceImage, "lab", runtime.GOARCH, time.Now().UTC().Truncate(time.Second), []byte("root"), []byte("boot"), payload)

			v := &signedUpdateVerifier{
				keysPath:       keysPath,
				floorPath:      filepath.Join(dir, "floor-"+tc.name+".json"),
				buildManifest:  filepath.Join(dir, "missing-build.json"),
				arch:           runtime.GOARCH,
				bootPartUUIDFn: func() string { return bootID },
			}
			stmtRec := httptest.NewRecorder()
			v.handleStatement(stmtRec, httptest.NewRequest(http.MethodPut, "/update/ze-statement", bytes.NewReader(envBody)))
			if stmtRec.Code != http.StatusOK {
				t.Fatalf("handleStatement status %d: %s", stmtRec.Code, stmtRec.Body.String())
			}

			mbrRec := httptest.NewRecorder()
			v.handleMBR(diskPath)(mbrRec, httptest.NewRequest(http.MethodPut, "/update/mbr", bytes.NewReader(payload)))
			if mbrRec.Code != http.StatusOK {
				t.Fatalf("handleMBR status %d: %s", mbrRec.Code, mbrRec.Body.String())
			}
			if got := strings.TrimSpace(mbrRec.Body.String()); got != hex.EncodeToString(sum[:]) {
				t.Fatalf("response digest = %q, want received payload digest %q", got, hex.EncodeToString(sum[:]))
			}

			diskAfter, err := os.ReadFile(diskPath)
			if err != nil {
				t.Fatal(err)
			}
			want := mbr.Configure(uint32(uint64(vmLBA)+tc.wantShft), uint32(uint64(cmdLBA)+tc.wantShft), 0)
			if !bytes.Equal(diskAfter[:mbrBootCodeBytes], want[:mbrBootCodeBytes]) {
				t.Fatalf("MBR boot code bytes mismatch for %s", tc.name)
			}
			if !bytes.Equal(diskAfter[mbrBootCodeBytes:512], tail[:]) {
				t.Fatalf("bytes 440..511 changed on %s", tc.name)
			}
		})
	}
}
