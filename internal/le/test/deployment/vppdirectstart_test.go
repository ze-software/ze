package testdeployment

import (
	"slices"
	"testing"
)

// VALIDATES: a file of the host in the maps of VPP is found, and a memory file, a
// device and a mapping without a file are not.
// PREVENTS: a proof that passes while VPP maps a library of the host.
func TestMappedDriveFilesFindsTheFilesOfTheHost(t *testing.T) {
	const maps = `55d0c0a00000-55d0c0a28000 r--p 00000000 00:01 1031 /memfd:vpp (deleted)
7f1200000000-7f1200021000 rw-p 00000000 00:00 0
7f1260000000-7f1260010000 rw-s 00000000 00:19 12 /dev/shm/ze-vpp-global_vm
7f1261000000-7f1261200000 rw-s 00000000 00:10 77 /anon_hugepage (deleted)
7f1262000000-7f1262004000 r--p 00000000 00:01 1040 /memfd:lib/libvlib.so.26.06 (deleted)
7f1263000000-7f1263003000 r--p 00000000 08:01 555 /usr/lib/x86_64-linux-gnu/libgcc_s.so.1
7f1263003000-7f1263019000 r-xp 00003000 08:01 555 /usr/lib/x86_64-linux-gnu/libgcc_s.so.1
7f1264000000-7f1264003000 r--p 00000000 08:01 556 /usr/lib/x86_64-linux-gnu/libc.so.6
7ffd00000000-7ffd00021000 rw-p 00000000 00:00 0 [stack]
`
	want := []string{"/usr/lib/x86_64-linux-gnu/libgcc_s.so.1", "/usr/lib/x86_64-linux-gnu/libc.so.6"}
	if got := mappedDriveFiles(maps); !slices.Equal(got, want) {
		t.Fatalf("mappedDriveFiles answers %q, want %q", got, want)
	}
}
