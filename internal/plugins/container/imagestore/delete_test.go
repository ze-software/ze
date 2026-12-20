//go:build linux

// Design: docs/architecture/container/image-store.md -- deletion, protected images and store totals

package imagestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

// TestDeleteImageAndDeleteAllProtection proves AC-13: deleting a current or
// previous generation image or a held image is refused naming the container
// and generation; deleting an unused image succeeds; delete-all removes only
// unused images, reports kept images with their reasons, and empties blobs/.
func TestDeleteImageAndDeleteAllProtection(t *testing.T) {
	f, _, _ := newGenFixture(t)
	imgPrev := f.put(t, "app/web", "latest", "prev\n")
	if _, err := f.store.FetchImage(f.ctx, imgPrev.reference); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Resolve(f.ctx, container.ResolveRequest{Instance: "web", Reference: imgPrev.reference}); err != nil {
		t.Fatal(err)
	}

	imgCur := f.put(t, "app/web", "latest", "cur\n")
	if _, err := f.store.UpdateImage(f.ctx, "web"); err != nil {
		t.Fatal(err)
	}

	imgUnused := f.put(t, "app/unused", "v1", "unused\n")
	if _, err := f.store.FetchImage(f.ctx, imgUnused.reference); err != nil {
		t.Fatal(err)
	}

	// Refuse deleting current image.
	_, err := f.store.DeleteImage(f.ctx, imgCur.digest)
	curRefusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("delete current answered %v, want opererr", err)
	}
	if !strings.Contains(curRefusal.Problem(), "web") || !strings.Contains(curRefusal.Problem(), "current") {
		t.Errorf("current refusal %q does not name web and current", curRefusal.Problem())
	}

	// Refuse deleting previous image.
	_, err = f.store.DeleteImage(f.ctx, imgPrev.digest)
	prevRefusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("delete previous answered %v, want opererr", err)
	}
	if !strings.Contains(prevRefusal.Problem(), "web") || !strings.Contains(prevRefusal.Problem(), "previous") {
		t.Errorf("previous refusal %q does not name web and previous", prevRefusal.Problem())
	}

	// Refuse deleting an actively held image.
	release := f.store.Hold("other", container.Ready{Digest: imgUnused.digest})
	if _, err := f.store.DeleteImage(f.ctx, imgUnused.digest); err == nil {
		release()
		t.Fatal("delete of held image succeeded")
	}
	release()

	// ListImages marks previous-only image as ImageStatePrevious and merges UsedBy.
	rows, err := f.store.ListImages(f.ctx)
	if err != nil {
		t.Fatalf("ListImages: %v", err)
	}
	var sawPrev, sawCur bool
	for _, row := range rows {
		if row.Digest == imgPrev.digest {
			sawPrev = true
			if row.State != container.ImageStatePrevious {
				t.Errorf("previous image state = %v, want ImageStatePrevious", row.State)
			}
			if !slices.Equal(row.UsedBy, []string{"web"}) {
				t.Errorf("previous image used-by = %v, want [web]", row.UsedBy)
			}
		}
		if row.Digest == imgCur.digest {
			sawCur = true
			if row.State != container.ImageStatePresent {
				t.Errorf("current image state = %v, want ImageStatePresent", row.State)
			}
			if !slices.Equal(row.UsedBy, []string{"web"}) {
				t.Errorf("current image used-by = %v, want [web]", row.UsedBy)
			}
		}
	}
	if !sawPrev || !sawCur {
		t.Fatalf("listing missing expected images: %+v", rows)
	}

	// DeleteAllImages removes unused and keeps current + previous, and empties blobs/.
	blobFile := filepath.Join(f.store.path, blobsFolder, "sha256-"+strings.Repeat("b", digestHexLength))
	if err := os.WriteFile(blobFile, []byte("leftover"), blobMode); err != nil {
		t.Fatal(err)
	}
	allAns, err := f.store.DeleteAllImages(f.ctx)
	if err != nil {
		t.Fatalf("DeleteAllImages: %v", err)
	}
	if len(allAns.Deleted) != 1 || allAns.Deleted[0].Digest != imgUnused.digest {
		t.Fatalf("deleted = %+v, want [%s]", allAns.Deleted, imgUnused.digest)
	}
	if len(allAns.Kept) != 2 {
		t.Fatalf("kept = %+v, want 2 images", allAns.Kept)
	}
	if _, statErr := os.Lstat(blobFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("leftover blob still exists after DeleteAllImages: %v", statErr)
	}

	// Single DeleteImage succeeds on an unused image.
	imgSingle := f.put(t, "app/single", "v1", "single\n")
	if _, err := f.store.FetchImage(f.ctx, imgSingle.reference); err != nil {
		t.Fatal(err)
	}
	singleAns, err := f.store.DeleteImage(f.ctx, imgSingle.digest)
	if err != nil {
		t.Fatalf("DeleteImage unused: %v", err)
	}
	if len(singleAns.Deleted) != 1 || singleAns.Deleted[0].Digest != imgSingle.digest || len(singleAns.Kept) != 0 {
		t.Fatalf("single delete answer = %+v, want deleted %s", singleAns, imgSingle.digest)
	}
}

// TestDeleteAllImagesFailsClosedWhenStateUnreadable proves DeleteAllImages
// refuses to delete anything when a configured container's generation record
// cannot be decoded.
func TestDeleteAllImagesFailsClosedWhenStateUnreadable(t *testing.T) {
	f, _, _ := newGenFixture(t)
	img := f.put(t, "app/web", "latest", "keep\n")
	if _, err := f.store.FetchImage(f.ctx, img.reference); err != nil {
		t.Fatal(err)
	}
	f.engine.state[generationKey("web")] = []byte("{not-json")

	if _, err := f.store.DeleteAllImages(f.ctx); err == nil {
		t.Fatal("DeleteAllImages succeeded with unreadable generation state")
	}
	rows, err := f.withRootRows()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Digest != img.digest {
		t.Fatalf("images after failed delete-all = %+v, want %s kept", rows, img.digest)
	}
}

func (f fetchFixture) withRootRows() ([]container.ImageRow, error) {
	var rows []container.ImageRow
	err := f.store.withRoot(func(root *storeRoot) error {
		var listErr error
		rows, listErr = root.images()
		return listErr
	})
	return rows, err
}

// TestStoreTotalsReportsCapsNotEnforcedAndLayers proves StoreTotals returns
// CapsEnforced false, filesystem total/free/reserve, and scanned layer usage.
func TestStoreTotalsReportsCapsNotEnforcedAndLayers(t *testing.T) {
	f := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	cfg := &appliedConfigSnapshot{}
	f.store.config = cfg
	const total = uint64(10 << 30)
	const free = uint64(4 << 30)
	f.store.space = func(string) (diskspace.Blocks, error) {
		return diskspace.Blocks{Total: total, Available: free, Size: 1}, nil
	}
	img := f.put(t, "app/totals", "v1", "totals\n")
	_ = cfg.apply(context.Background(), configSnapshot{
		instances: []configuredInstance{{
			name:             "web",
			reference:        img.reference,
			storageMebibytes: 128,
		}},
	})
	if _, err := f.store.FetchImage(f.ctx, img.reference); err != nil {
		t.Fatal(err)
	}
	readyAns, err := f.store.Resolve(f.ctx, container.ResolveRequest{Instance: "web", Reference: img.reference})
	if err != nil {
		t.Fatal(err)
	}
	ready, ok := readyAns.(container.Ready)
	if !ok {
		t.Fatalf("Resolve returned %T, want container.Ready", readyAns)
	}
	payload := []byte("hello-layer")
	if err := os.WriteFile(filepath.Join(ready.WritableFolder, "data"), payload, 0o600); err != nil {
		t.Fatal(err)
	}

	totals, err := f.store.StoreTotals(f.ctx)
	if err != nil {
		t.Fatalf("StoreTotals: %v", err)
	}
	if totals.CapsEnforced {
		t.Error("CapsEnforced = true, want false while capped storage is deferred")
	}
	if totals.Path != f.store.path || totals.Total != total || totals.Free != free || totals.Reserve != storeReserve(total) {
		t.Errorf("totals = %+v, want path=%s total=%d free=%d reserve=%d", totals, f.store.path, total, free, storeReserve(total))
	}
	if len(totals.Layers) != 1 {
		t.Fatalf("layers = %+v, want 1", totals.Layers)
	}
	layer := totals.Layers[0]
	if layer.Instance != "web" || layer.Digest != img.digest || layer.Size != 128<<20 || layer.Used != uint64(len(payload)) {
		t.Errorf("layer = %+v, want web %s size=%d used=%d", layer, img.digest, uint64(128<<20), len(payload))
	}
}
