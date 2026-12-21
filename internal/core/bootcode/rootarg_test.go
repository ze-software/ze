// Design: docs/architecture/appliance/on-device-installer.md -- locating root=PARTUUID in the image boot filesystem

package bootcode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/thirdparty/fat"
)

func buildBootFAT(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	fw, err := fat.NewWriter(&buf)
	if err != nil {
		t.Fatalf("fat.NewWriter: %v", err)
	}
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if err := fw.Mkdir("/loader", now); err != nil {
		t.Fatalf("Mkdir /loader: %v", err)
	}
	if err := fw.Mkdir("/loader/entries", now); err != nil {
		t.Fatalf("Mkdir /loader/entries: %v", err)
	}
	for path, content := range files {
		w, err := fw.File(path, now)
		if err != nil {
			t.Fatalf("File %s: %v", path, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("Write %s: %v", path, err)
		}
	}
	if err := fw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	return buf.Bytes()
}

func testGokrazyGUID(host uint32, part byte) [16]byte {
	g := [16]byte{0xc1, 0x4c, 0xc2, 0x60, 0xf9, 0xf3, 0x7a, 0x42, 0x81, 0x99}
	binary.BigEndian.PutUint32(g[10:14], host)
	g[14] = 0x00
	g[15] = part
	return g
}

// TestRootArgumentIsFoundInBothFiles validates FormatGPTPartUUID and
// FindRootArgs over a FAT16B boot filesystem written with internal/thirdparty/fat,
// checking both exact byte ranges and refusals for non-FAT, missing files,
// missing root=, duplicate root=, and wrong IDs.
func TestRootArgumentIsFoundInBothFiles(t *testing.T) {
	bootGUID := testGokrazyGUID(0x01020304, 1)
	wantID := "60c24cc1-f3f9-427a-8199-010203040001"
	if got := FormatGPTPartUUID(bootGUID); got != wantID {
		t.Fatalf("FormatGPTPartUUID = %q, want %q", got, wantID)
	}
	otherID := "60c24cc1-f3f9-427a-8199-deadbeef0001"
	cmdline := "console=tty1 root=PARTUUID=" + wantID + "/PARTNROFF=1 ro " + strings.Repeat(" ", 16) + "\n"
	loader := "title gokrazy\nlinux /vmlinuz\noptions " + cmdline

	bootFS := buildBootFAT(t, map[string]string{
		CmdlinePath:     cmdline,
		LoaderEntryPath: loader,
	})
	locs, err := FindRootArgs(bootFS, bootGUID)
	if err != nil {
		t.Fatalf("FindRootArgs: %v", err)
	}
	gotCmd := string(bootFS[locs.Cmdline.Offset : locs.Cmdline.Offset+locs.Cmdline.Length])
	if gotCmd != wantID {
		t.Errorf("cmdline range bytes = %q, want %q", gotCmd, wantID)
	}
	gotLoader := string(bootFS[locs.LoaderEntry.Offset : locs.LoaderEntry.Offset+locs.LoaderEntry.Length])
	if gotLoader != wantID {
		t.Errorf("loader range bytes = %q, want %q", gotLoader, wantID)
	}

	cases := []struct {
		name      string
		img       []byte
		wantMatch string
	}{
		{
			name:      "non-FAT bytes",
			img:       bytes.Repeat([]byte{0xaa}, 1024),
			wantMatch: "FAT",
		},
		{
			name:      "truncated below 512 bytes",
			img:       []byte("short"),
			wantMatch: "512",
		},
		{
			name:      "missing cmdline",
			img:       buildBootFAT(t, map[string]string{LoaderEntryPath: loader}),
			wantMatch: CmdlinePath,
		},
		{
			name:      "missing loader entry",
			img:       buildBootFAT(t, map[string]string{CmdlinePath: cmdline}),
			wantMatch: LoaderEntryPath,
		},
		{
			name: "cmdline missing root=",
			img: buildBootFAT(t, map[string]string{
				CmdlinePath:     "console=tty1 ro\n",
				LoaderEntryPath: loader,
			}),
			wantMatch: CmdlinePath,
		},
		{
			name: "loader entry missing root=",
			img: buildBootFAT(t, map[string]string{
				CmdlinePath:     cmdline,
				LoaderEntryPath: "title gokrazy\noptions console=tty1 ro\n",
			}),
			wantMatch: LoaderEntryPath,
		},
		{
			name: "cmdline duplicate root=",
			img: buildBootFAT(t, map[string]string{
				CmdlinePath:     "root=PARTUUID=" + wantID + "/PARTNROFF=1 root=PARTUUID=" + wantID + "/PARTNROFF=1\n",
				LoaderEntryPath: loader,
			}),
			wantMatch: CmdlinePath,
		},
		{
			name: "loader entry duplicate root=",
			img: buildBootFAT(t, map[string]string{
				CmdlinePath:     cmdline,
				LoaderEntryPath: "title gokrazy\noptions root=PARTUUID=" + wantID + "/PARTNROFF=1 root=PARTUUID=" + wantID + "/PARTNROFF=1\n",
			}),
			wantMatch: LoaderEntryPath,
		},
		{
			name: "wrong boot ID in cmdline",
			img: buildBootFAT(t, map[string]string{
				CmdlinePath:     "root=PARTUUID=" + otherID + "/PARTNROFF=1\n",
				LoaderEntryPath: loader,
			}),
			wantMatch: CmdlinePath,
		},
		{
			name: "wrong boot ID in loader entry",
			img: buildBootFAT(t, map[string]string{
				CmdlinePath:     cmdline,
				LoaderEntryPath: "title gokrazy\noptions root=PARTUUID=" + otherID + "/PARTNROFF=1\n",
			}),
			wantMatch: LoaderEntryPath,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := FindRootArgs(tc.img, bootGUID)
			if !errors.Is(err, ErrInvalidBootRootArg) {
				t.Fatalf("err = %v, want ErrInvalidBootRootArg", err)
			}
			if !strings.Contains(err.Error(), tc.wantMatch) {
				t.Errorf("err = %q, want substring %q", err.Error(), tc.wantMatch)
			}
		})
	}
}
