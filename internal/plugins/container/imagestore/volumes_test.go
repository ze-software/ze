//go:build linux

// Design: docs/architecture/container/image-store.md -- uncapped volumes: resolve, listing and deletion

package imagestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
)

// TestVolumesSurviveUpdateAndRollback proves AC-24: Resolve creates volume
// folders with mode 0700 and populates Ready.Volumes, and data written to a
// volume survives image update and rollback.
func TestVolumesSurviveUpdateAndRollback(t *testing.T) {
	f, _, cfg := newGenFixture(t)
	_ = cfg.apply(context.Background(), configSnapshot{
		instances: []configuredInstance{{
			name:             "web",
			reference:        f.registry.Host() + "/app/web:latest",
			storageMebibytes: storageSizeMiBDefault,
			volumes: map[string]configuredVolume{
				"data": {name: "data", destination: "/data", sizeMebibytes: 64},
			},
		}},
	})
	imgA := f.put(t, "app/web", "latest", "a\n")
	if _, err := f.store.FetchImage(f.ctx, imgA.reference); err != nil {
		t.Fatal(err)
	}
	req := container.ResolveRequest{
		Instance:  "web",
		Reference: imgA.reference,
		Volumes:   []container.VolumeRequest{{Name: "data", Destination: "/data", SizeMebibytes: 64}},
	}
	readyA := mustReady(t, f.store, req)
	if len(readyA.Volumes) != 1 || readyA.Volumes[0].Name != "data" || readyA.Volumes[0].Destination != "/data" {
		t.Fatalf("volumes = %+v, want one data -> /data volume", readyA.Volumes)
	}
	wantDir := filepath.Join(f.store.path, volumesFolder, "web", "data")
	if readyA.Volumes[0].Folder != wantDir {
		t.Fatalf("volume folder = %s, want %s", readyA.Volumes[0].Folder, wantDir)
	}
	info, err := os.Lstat(wantDir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != storeMode {
		t.Fatalf("volume dir stat = %v (%v), want mode 0700 dir", info, err)
	}
	marker := filepath.Join(wantDir, "persisted")
	if err := os.WriteFile(marker, []byte("keep-me"), 0o600); err != nil {
		t.Fatal(err)
	}

	f.put(t, "app/web", "latest", "b\n")
	if _, err := f.store.UpdateImage(f.ctx, "web"); err != nil {
		t.Fatal(err)
	}
	readyB := mustReady(t, f.store, req)
	if got, err := os.ReadFile(filepath.Join(readyB.Volumes[0].Folder, "persisted")); err != nil || string(got) != "keep-me" {
		t.Fatalf("after update volume data = %q (%v), want keep-me", got, err)
	}

	if _, err := f.store.RollbackImage(f.ctx, "web"); err != nil {
		t.Fatal(err)
	}
	readyBack := mustReady(t, f.store, req)
	if got, err := os.ReadFile(filepath.Join(readyBack.Volumes[0].Folder, "persisted")); err != nil || string(got) != "keep-me" {
		t.Fatalf("after rollback volume data = %q (%v), want keep-me", got, err)
	}
}

func mustReady(t *testing.T, store *Store, req container.ResolveRequest) container.Ready {
	t.Helper()
	ans, err := store.Resolve(context.Background(), req)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	ready, ok := ans.(container.Ready)
	if !ok {
		t.Fatalf("Resolve answered %#v, want Ready", ans)
	}
	return ready
}

// TestListAndDeleteVolumes proves AC-23 and AC-24: ListVolumes reports in-use
// and orphan volumes with used bytes; DeleteVolume refuses a declared volume
// naming the config statement to remove, and deletes an orphan volume
// returning its size.
func TestListAndDeleteVolumes(t *testing.T) {
	f, _, cfg := newGenFixture(t)
	_ = cfg.apply(context.Background(), configSnapshot{
		instances: []configuredInstance{{
			name:             "web",
			reference:        f.registry.Host() + "/app/web:latest",
			storageMebibytes: storageSizeMiBDefault,
			volumes: map[string]configuredVolume{
				"data": {name: "data", destination: "/data", sizeMebibytes: 64},
			},
		}},
	})
	inUseDir := filepath.Join(f.store.path, volumesFolder, "web", "data")
	orphanDir := filepath.Join(f.store.path, volumesFolder, "old", "cache")
	if err := os.MkdirAll(inUseDir, storeMode); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(orphanDir, storeMode); err != nil {
		t.Fatal(err)
	}
	inUseData := []byte("hello-world")
	orphanData := []byte("orphan-bytes-123")
	if err := os.WriteFile(filepath.Join(inUseDir, "f"), inUseData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanDir, "f"), orphanData, 0o600); err != nil {
		t.Fatal(err)
	}

	rows, err := f.store.ListVolumes(f.ctx)
	if err != nil {
		t.Fatalf("ListVolumes: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("volumes = %+v, want 2 rows", rows)
	}
	if rows[0].Instance != "old" || rows[0].Name != "cache" || rows[0].State != container.VolumeStateOrphan || rows[0].Used != uint64(len(orphanData)) || rows[0].Size != 0 {
		t.Errorf("orphan row = %+v", rows[0])
	}
	if rows[1].Instance != "web" || rows[1].Name != "data" || rows[1].State != container.VolumeStateInUse || rows[1].Used != uint64(len(inUseData)) || rows[1].Size != 64<<20 {
		t.Errorf("in-use row = %+v", rows[1])
	}

	// Refuse deleting declared volume.
	_, err = f.store.DeleteVolume(f.ctx, "web", "data")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("delete declared volume answered %v, want opererr", err)
	}
	wantFix := "delete container instance web volume data"
	if !strings.Contains(refusal.Fix(), wantFix) {
		t.Errorf("fix = %q, want %q", refusal.Fix(), wantFix)
	}

	// Delete orphan volume succeeds and reports size, removing empty parent.
	deleted, err := f.store.DeleteVolume(f.ctx, "old", "cache")
	if err != nil {
		t.Fatalf("delete orphan volume: %v", err)
	}
	if deleted.Instance != "old" || deleted.Name != "cache" || deleted.Size != uint64(len(orphanData)) {
		t.Fatalf("deleted = %+v, want old/cache size=%d", deleted, len(orphanData))
	}
	if _, statErr := os.Lstat(filepath.Join(f.store.path, volumesFolder, "old")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("empty orphan parent directory still exists: %v", statErr)
	}
}
