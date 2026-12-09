// Design: docs/architecture/container/image-store.md -- the free-space reserve the doctor check reads

package imagestore

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
)

// TestCheckStoreSpaceAnswersTheReserve proves the store's space check, which
// the doctor check container-store reports under doctor-container-store-full,
// applies the reserve a fetch applies: a filesystem one byte under the
// reserve answers an operator error naming the free bytes, the reserve and
// the command that frees space; one that holds exactly the reserve answers
// nil; and a space that cannot be read, a filesystem of zero bytes and a
// byte count past uint64 each answer an operator error, never nil.
//
// Method: a store over a temporary data directory, its space function
// replaced so no disk is filled. The reserve of a 1 GiB filesystem is the
// 64 MiB floor, computed by storeReserve, the function a fetch reads.
//
// MUTATION: answer nil when readSpace fails and the unreadable cases pass
// silently; compare free <= reserve and the exact-reserve case is reported.
func TestCheckStoreSpaceAnswersTheReserve(t *testing.T) {
	store := openStore(t.TempDir(), nil)
	total := uint64(1 << 30)
	reserve := storeReserve(total)
	answer := func(blocks diskspace.Blocks, err error) error {
		t.Helper()
		store.space = func(path string) (diskspace.Blocks, error) {
			if path != store.path {
				t.Errorf("the space of %s was read, want the store root %s", path, store.path)
			}
			return blocks, err
		}
		return store.CheckStoreSpace()
	}

	below := answer(diskspace.Blocks{Total: total, Available: reserve - 1, Size: 1}, nil)
	var refusal *opererr.Error
	if !errors.As(below, &refusal) {
		t.Fatalf("a filesystem below its reserve answered %v, want an operator error", below)
	}
	for _, number := range []uint64{reserve - 1, reserve} {
		if !strings.Contains(refusal.Problem(), strconv.FormatUint(number, 10)) {
			t.Errorf("the refusal %q does not name %d", refusal.Problem(), number)
		}
	}
	if !strings.Contains(refusal.Problem(), store.path) {
		t.Errorf("the refusal %q does not name the store %s", refusal.Problem(), store.path)
	}
	if refusal.Fix() != container.FixDeleteAllImages {
		t.Errorf("the fix is %q, want %q", refusal.Fix(), container.FixDeleteAllImages)
	}

	if err := answer(diskspace.Blocks{Total: total, Available: reserve, Size: 1}, nil); err != nil {
		t.Errorf("a filesystem that holds exactly its reserve was reported: %v", err)
	}
	// The block size multiplies both counts: 4096-byte blocks.
	if err := answer(diskspace.Blocks{Total: total / 4096, Available: reserve / 4096, Size: 4096}, nil); err != nil {
		t.Errorf("a filesystem of 4096-byte blocks that holds its reserve was reported: %v", err)
	}

	statfs := errors.New("input/output error")
	unreadable := []struct {
		name   string
		blocks diskspace.Blocks
		err    error
	}{
		{name: "statfs failed", err: statfs},
		{name: "zero bytes", blocks: diskspace.Blocks{Total: 0, Available: 0, Size: 4096}},
		{name: "zero block size", blocks: diskspace.Blocks{Total: total, Available: total, Size: 0}},
		{name: "past uint64", blocks: diskspace.Blocks{Total: 1 << 62, Available: 1 << 62, Size: 8}},
	}
	for _, tc := range unreadable {
		t.Run(tc.name, func(t *testing.T) {
			err := answer(tc.blocks, tc.err)
			var refusal *opererr.Error
			if !errors.As(err, &refusal) {
				t.Fatalf("a space that cannot be read answered %v, want an operator error", err)
			}
			if !strings.Contains(refusal.Problem(), "cannot be read") {
				t.Errorf("the refusal %q does not say the space cannot be read", refusal.Problem())
			}
			if refusal.Fix() != container.FixShowKernelLog {
				t.Errorf("the fix is %q, want %q", refusal.Fix(), container.FixShowKernelLog)
			}
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Errorf("the refusal %v does not carry the statfs error", err)
				}
			}
		})
	}
}
