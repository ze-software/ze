//go:build linux

// Design: docs/architecture/container/image-store.md -- ext4 project-quota allocation, enforcement and usage reporting

package imagestore

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/projquota"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/test/ociregistry"
	"github.com/ze-software/ze/pkg/zefs"
)

type quotaLimitCall struct {
	path      string
	projectID uint32
	limit     uint64
}

type quotaAssignCall struct {
	dir       string
	projectID uint32
}

// fakeQuota is a mutex-guarded in-memory stand-in for projquota operations.
type fakeQuota struct {
	mu           sync.Mutex
	state        projquota.Status
	projects     map[string]uint32
	usage        map[uint32]projquota.Usage
	readProjErr  error
	readUsageErr error
	assignErr    error
	setLimitErr  error

	readProjCalls int
	assignCalls   []quotaAssignCall
	limitCalls    []quotaLimitCall
}

func newFakeQuota(state projquota.State) *fakeQuota {
	return &fakeQuota{
		state:    projquota.Status{State: state},
		projects: map[string]uint32{},
		usage:    map[uint32]projquota.Usage{},
	}
}

func (q *fakeQuota) ops() quotaOps {
	return quotaOps{
		probe: func(string) projquota.Status {
			q.mu.Lock()
			defer q.mu.Unlock()
			return q.state
		},
		readProject: func(dir string) (uint32, error) {
			q.mu.Lock()
			defer q.mu.Unlock()
			q.readProjCalls++
			if q.readProjErr != nil {
				return 0, q.readProjErr
			}
			return q.projects[dir], nil
		},
		assignProject: func(dir string, id uint32) error {
			q.mu.Lock()
			defer q.mu.Unlock()
			q.assignCalls = append(q.assignCalls, quotaAssignCall{dir: dir, projectID: id})
			if q.assignErr != nil {
				return q.assignErr
			}
			q.projects[dir] = id
			return nil
		},
		setLimit: func(path string, id uint32, limit uint64) error {
			q.mu.Lock()
			defer q.mu.Unlock()
			q.limitCalls = append(q.limitCalls, quotaLimitCall{path: path, projectID: id, limit: limit})
			if q.setLimitErr != nil {
				return q.setLimitErr
			}
			u := q.usage[id]
			u.LimitBytes = limit
			q.usage[id] = u
			return nil
		},
		readUsage: func(_ string, id uint32) (projquota.Usage, error) {
			q.mu.Lock()
			defer q.mu.Unlock()
			if q.readUsageErr != nil {
				return projquota.Usage{}, q.readUsageErr
			}
			return q.usage[id], nil
		},
	}
}

func encodeProjectIDCounter(id uint32) []byte {
	var buf [projectIDCounterBytes]byte
	binary.BigEndian.PutUint32(buf[:], id)
	return buf[:]
}

// TestAllocateProjectIDSkipsUsedIDs validates AC-1 and R-3: allocation starts
// at projectIDBase (1000), skips IDs with non-zero UsedBytes or LimitBytes,
// persists the incremented counter before returning, stays race-free under
// concurrent callers, rejects malformed counters, and fails closed on
// readUsage errors and uint32 exhaustion.
func TestAllocateProjectIDSkipsUsedIDs(t *testing.T) {
	ctx := context.Background()
	engine := newFakeEngine()
	store := openStore(t.TempDir(), nil)
	store.engine = engine.link()
	fq := newFakeQuota(projquota.StateEnforced)
	fq.usage[1000] = projquota.Usage{UsedBytes: 4096}
	fq.usage[1001] = projquota.Usage{LimitBytes: 64 << 20}
	store.quota = fq.ops()

	id, err := store.allocateProjectID(ctx, engine)
	if err != nil {
		t.Fatalf("allocateProjectID: %v", err)
	}
	if id != 1002 {
		t.Fatalf("allocated id = %d, want 1002", id)
	}
	raw, found := engine.state[zefs.KeyContainerProjectID.Key()]
	if !found || len(raw) != projectIDCounterBytes {
		t.Fatalf("persisted counter = %x (found=%v), want 4 bytes", raw, found)
	}
	if got := binary.BigEndian.Uint32(raw); got != 1003 {
		t.Fatalf("persisted counter = %d, want 1003", got)
	}

	// Concurrent allocation produces distinct sequential IDs.
	const callers = 16
	results := make(chan uint32, callers)
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			got, allocErr := store.allocateProjectID(ctx, engine)
			if allocErr != nil {
				errs <- allocErr
				return
			}
			results <- got
		})
	}
	wg.Wait()
	close(results)
	close(errs)
	for allocErr := range errs {
		t.Fatalf("concurrent allocateProjectID failed: %v", allocErr)
	}
	seen := map[uint32]bool{}
	for got := range results {
		if seen[got] {
			t.Fatalf("duplicate project id allocated: %d", got)
		}
		seen[got] = true
	}
	if len(seen) != callers {
		t.Fatalf("allocated %d distinct ids, want %d", len(seen), callers)
	}
	if got := binary.BigEndian.Uint32(engine.state[zefs.KeyContainerProjectID.Key()]); got != 1003+callers {
		t.Fatalf("final counter = %d, want %d", got, 1003+callers)
	}

	// Malformed counter values are refused.
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{name: "short", raw: []byte{1, 2}},
		{name: "zero", raw: encodeProjectIDCounter(0)},
		{name: "below-base", raw: encodeProjectIDCounter(projectIDBase - 1)},
	} {
		engine.state[zefs.KeyContainerProjectID.Key()] = tc.raw
		if _, err := store.allocateProjectID(ctx, engine); err == nil {
			t.Errorf("%s: allocateProjectID succeeded on malformed counter %x", tc.name, tc.raw)
		}
	}

	// Exhaustion at math.MaxUint32 fails closed without wrapping.
	engine.state[zefs.KeyContainerProjectID.Key()] = encodeProjectIDCounter(math.MaxUint32)
	_, err = store.allocateProjectID(ctx, engine)
	exhausted, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("exhaustion returned %v, want *opererr.Error", err)
	}
	if !strings.Contains(exhausted.Problem(), "exhausted") || !strings.Contains(exhausted.Fix(), "ze show doctor") {
		t.Errorf("exhaustion error = %q / fix %q, want exhausted and ze show doctor", exhausted.Problem(), exhausted.Fix())
	}

	// readUsage error fails closed without advancing the counter.
	engine.state[zefs.KeyContainerProjectID.Key()] = encodeProjectIDCounter(2000)
	fq.mu.Lock()
	fq.readUsageErr = errors.New("boom")
	fq.mu.Unlock()
	if _, err := store.allocateProjectID(ctx, engine); err == nil {
		t.Fatal("allocateProjectID succeeded when readUsage failed")
	}
	if got := binary.BigEndian.Uint32(engine.state[zefs.KeyContainerProjectID.Key()]); got != 2000 {
		t.Fatalf("counter advanced to %d after readUsage failure, want 2000", got)
	}
}

// TestApplyFolderCapAssignsAndResizes validates AC-1 and AC-6: non-enforcing
// probes skip all quota calls, empty folders with id 0 receive a newly
// allocated id and limit, existing capped folders reuse their id and resize,
// and non-empty uncapped folders fail with exact remediation commands.
func TestApplyFolderCapAssignsAndResizes(t *testing.T) {
	ctx := context.Background()
	engine := newFakeEngine()
	store := openStore(t.TempDir(), nil)
	store.engine = engine.link()

	// Non-enforcing states do nothing.
	for _, state := range []projquota.State{projquota.StateNotEnforced, projquota.StateNoFeature, projquota.StateUnknown} {
		fq := newFakeQuota(state)
		store.quota = fq.ops()
		if err := store.applyFolderCap(ctx, engine, filepath.Join(store.path, "layers", "web", "d"), "web", "", 128); err != nil {
			t.Fatalf("state %s: applyFolderCap failed: %v", state, err)
		}
		if fq.readProjCalls != 0 || len(fq.assignCalls) != 0 || len(fq.limitCalls) != 0 {
			t.Fatalf("state %s: unexpected quota calls (read=%d assign=%d limit=%d)", state, fq.readProjCalls, len(fq.assignCalls), len(fq.limitCalls))
		}
	}

	// Enforced: empty folder gets a new ID and hard limit.
	fq := newFakeQuota(projquota.StateEnforced)
	store.quota = fq.ops()
	layerDir := filepath.Join(store.path, layersFolder, "web", "layer")
	if err := store.applyFolderCap(ctx, engine, layerDir, "web", "", 128); err != nil {
		t.Fatalf("applyFolderCap initial: %v", err)
	}
	if len(fq.assignCalls) != 1 || fq.assignCalls[0].dir != layerDir || fq.assignCalls[0].projectID != 1000 {
		t.Fatalf("assignCalls = %+v, want [{%s 1000}]", fq.assignCalls, layerDir)
	}
	if len(fq.limitCalls) != 1 || fq.limitCalls[0].projectID != 1000 || fq.limitCalls[0].limit != 128<<20 {
		t.Fatalf("limitCalls = %+v, want [{... 1000 %d}]", fq.limitCalls, uint64(128<<20))
	}

	// Existing ID is reused without allocating on resize.
	if err := store.applyFolderCap(ctx, engine, layerDir, "web", "", 512); err != nil {
		t.Fatalf("applyFolderCap resize: %v", err)
	}
	if len(fq.assignCalls) != 1 {
		t.Fatalf("assignCalls grew to %d on resize, want 1", len(fq.assignCalls))
	}
	if len(fq.limitCalls) != 2 || fq.limitCalls[1].projectID != 1000 || fq.limitCalls[1].limit != 512<<20 {
		t.Fatalf("resize limitCalls = %+v, want id 1000 limit %d", fq.limitCalls, uint64(512<<20))
	}

	// Non-empty uncapped folder returns exact remediation for layer and volume.
	fq.mu.Lock()
	fq.assignErr = projquota.ErrFolderNotEmpty
	fq.mu.Unlock()
	uncappedLayer := filepath.Join(store.path, layersFolder, "app", "old")
	err := store.applyFolderCap(ctx, engine, uncappedLayer, "app", "", 64)
	layerRefusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("non-empty layer returned %v, want *opererr.Error", err)
	}
	if !strings.Contains(layerRefusal.Problem(), uncappedLayer) {
		t.Errorf("layer problem %q does not name %q", layerRefusal.Problem(), uncappedLayer)
	}
	if layerRefusal.Fix() != "ze clear container layer name app" {
		t.Errorf("layer fix = %q, want %q", layerRefusal.Fix(), "ze clear container layer name app")
	}

	uncappedVol := filepath.Join(store.path, volumesFolder, "app", "data")
	err = store.applyFolderCap(ctx, engine, uncappedVol, "app", "data", 32)
	volRefusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("non-empty volume returned %v, want *opererr.Error", err)
	}
	if !strings.Contains(volRefusal.Problem(), uncappedVol) {
		t.Errorf("volume problem %q does not name %q", volRefusal.Problem(), uncappedVol)
	}
	if volRefusal.Fix() != "delete container instance app volume data" {
		t.Errorf("volume fix = %q, want %q", volRefusal.Fix(), "delete container instance app volume data")
	}

	// Resolve defaults zero StorageMebibytes to 256 MiB and zero volume size to 64 MiB.
	rf := newResolveFixture(t)
	rfq := newFakeQuota(projquota.StateEnforced)
	rf.store.quota = rfq.ops()
	digest := rf.plant(t, configurationJSON(t, map[string]any{"Cmd": []string{"run"}}), true)
	rf.bind(t, "redis", digest)
	ans, err := rf.store.Resolve(ctx, container.ResolveRequest{
		Instance:  "web",
		Reference: "redis",
		Volumes:   []container.VolumeRequest{{Name: "data", Destination: "/data"}},
	})
	if err != nil {
		t.Fatalf("Resolve with default caps: %v", err)
	}
	ready, ok := ans.(container.Ready)
	if !ok {
		t.Fatalf("Resolve answered %T, want container.Ready", ans)
	}
	rfq.mu.Lock()
	defer rfq.mu.Unlock()
	if len(rfq.assignCalls) != 2 {
		t.Fatalf("Resolve assignCalls = %+v, want 2 (layer + volume)", rfq.assignCalls)
	}
	if rfq.assignCalls[0].dir != ready.WritableFolder || rfq.assignCalls[1].dir != ready.Volumes[0].Folder {
		t.Errorf("Resolve assignCalls dirs = %+v, want layer %s then volume %s", rfq.assignCalls, ready.WritableFolder, ready.Volumes[0].Folder)
	}
	if len(rfq.limitCalls) != 2 || rfq.limitCalls[0].limit != uint64(storageSizeMiBDefault)<<20 || rfq.limitCalls[1].limit != uint64(volumeSizeMiBDefault)<<20 {
		t.Errorf("Resolve default limitCalls = %+v, want %d and %d", rfq.limitCalls, uint64(storageSizeMiBDefault)<<20, uint64(volumeSizeMiBDefault)<<20)
	}
}

// TestClearLayerReappliesCap validates AC-1: ClearLayer assigns a project ID
// and applies the instance's configured storageMebibytes limit to the
// recreated writable layer folder when project quotas are enforced.
func TestClearLayerReappliesCap(t *testing.T) {
	f, _, cfg := newGenFixture(t)
	_ = cfg.apply(context.Background(), configSnapshot{
		instances: []configuredInstance{{
			name:             "web",
			reference:        f.registry.Host() + "/app/web:latest",
			storageMebibytes: 192,
		}},
	})
	fq := newFakeQuota(projquota.StateEnforced)
	f.store.quota = fq.ops()

	img := f.put(t, "app/web", "latest", "clear-cap\n")
	if _, err := f.store.FetchImage(f.ctx, img.reference); err != nil {
		t.Fatal(err)
	}
	readyAns, err := f.store.Resolve(f.ctx, container.ResolveRequest{
		Instance:         "web",
		Reference:        img.reference,
		StorageMebibytes: 192,
	})
	if err != nil {
		t.Fatal(err)
	}
	ready, ok := readyAns.(container.Ready)
	if !ok {
		t.Fatalf("Resolve answered %T, want container.Ready", readyAns)
	}
	// Simulate the recreated folder having no project ID yet.
	fq.mu.Lock()
	delete(fq.projects, ready.WritableFolder)
	fq.assignCalls = nil
	fq.limitCalls = nil
	fq.mu.Unlock()

	cleared, err := f.store.ClearLayer(f.ctx, "web")
	if err != nil {
		t.Fatalf("ClearLayer: %v", err)
	}
	if !cleared.Cleared || !cleared.Restarted {
		t.Fatalf("ClearLayer = %+v, want cleared & restarted", cleared)
	}
	fq.mu.Lock()
	assigns := append([]quotaAssignCall(nil), fq.assignCalls...)
	limits := append([]quotaLimitCall(nil), fq.limitCalls...)
	fq.mu.Unlock()
	if len(assigns) != 1 || assigns[0].dir != ready.WritableFolder || assigns[0].projectID == 0 {
		t.Fatalf("assignCalls after ClearLayer = %+v, want 1 call on %s", assigns, ready.WritableFolder)
	}
	if len(limits) != 1 || limits[0].projectID != assigns[0].projectID || limits[0].limit != 192<<20 {
		t.Fatalf("limitCalls after ClearLayer = %+v, want id %d limit %d", limits, assigns[0].projectID, uint64(192<<20))
	}
}

// TestStoreTotalsAndVolumesReportQuota validates AC-1 and AC-3: CapsEnforced
// follows the quota probe state; layer, volume, and detail usage come from
// readUsage when enforced and a project ID is present, and fall back to
// dirSize when unenforced or when the folder carries project ID 0.
func TestStoreTotalsAndVolumesReportQuota(t *testing.T) {
	f := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	cfg := &appliedConfigSnapshot{}
	f.store.config = cfg
	f.store.space = func(string) (diskspace.Blocks, error) {
		return diskspace.Blocks{Total: 10 << 30, Available: 4 << 30, Size: 1}, nil
	}
	img := f.put(t, "app/quota", "v1", "quota\n")
	_ = cfg.apply(context.Background(), configSnapshot{
		instances: []configuredInstance{{
			name:             "web",
			reference:        img.reference,
			storageMebibytes: 128,
			volumes: map[string]configuredVolume{
				"capped":   {name: "capped", destination: "/capped", sizeMebibytes: 64},
				"uncapped": {name: "uncapped", destination: "/uncapped", sizeMebibytes: 32},
			},
		}},
	})
	if _, err := f.store.FetchImage(f.ctx, img.reference); err != nil {
		t.Fatal(err)
	}
	readyAns, err := f.store.Resolve(f.ctx, container.ResolveRequest{
		Instance:         "web",
		Reference:        img.reference,
		StorageMebibytes: 128,
		Volumes: []container.VolumeRequest{
			{Name: "capped", Destination: "/capped", SizeMebibytes: 64},
			{Name: "uncapped", Destination: "/uncapped", SizeMebibytes: 32},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ready, ok := readyAns.(container.Ready)
	if !ok {
		t.Fatalf("Resolve answered %T, want container.Ready", readyAns)
	}
	payload := []byte("small-payload")
	if err := os.WriteFile(filepath.Join(ready.WritableFolder, "f"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ready.Volumes[0].Folder, "f"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ready.Volumes[1].Folder, "f"), payload, 0o600); err != nil {
		t.Fatal(err)
	}

	fq := newFakeQuota(projquota.StateEnforced)
	fq.projects[ready.WritableFolder] = 1000
	fq.usage[1000] = projquota.Usage{UsedBytes: 8192, LimitBytes: 128 << 20}
	fq.projects[ready.Volumes[0].Folder] = 1001
	fq.usage[1001] = projquota.Usage{UsedBytes: 16384, LimitBytes: 64 << 20}
	// ready.Volumes[1] stays at project ID 0 -> dirSize fallback.
	f.store.quota = fq.ops()

	totals, err := f.store.StoreTotals(f.ctx)
	if err != nil {
		t.Fatalf("StoreTotals enforced: %v", err)
	}
	if !totals.CapsEnforced {
		t.Error("CapsEnforced = false, want true when StateEnforced")
	}
	if len(totals.Layers) != 1 || totals.Layers[0].Used != 8192 {
		t.Errorf("enforced layer = %+v, want Used=8192", totals.Layers)
	}

	vols, err := f.store.ListVolumes(f.ctx)
	if err != nil {
		t.Fatalf("ListVolumes enforced: %v", err)
	}
	if len(vols) != 2 {
		t.Fatalf("ListVolumes = %+v, want 2 rows", vols)
	}
	if vols[0].Name != "capped" || vols[0].Used != 16384 {
		t.Errorf("capped vol = %+v, want Used=16384", vols[0])
	}
	if vols[1].Name != "uncapped" || vols[1].Used != uint64(len(payload)) {
		t.Errorf("uncapped vol = %+v, want dirSize=%d", vols[1], len(payload))
	}

	detail, err := f.store.InstanceStoreDetail(f.ctx, "web")
	if err != nil {
		t.Fatalf("InstanceStoreDetail enforced: %v", err)
	}
	if detail.StorageUsed != 8192 {
		t.Errorf("detail.StorageUsed = %d, want 8192", detail.StorageUsed)
	}
	if len(detail.Volumes) != 2 || detail.Volumes[0].Used != 16384 || detail.Volumes[1].Used != uint64(len(payload)) {
		t.Errorf("detail.Volumes = %+v, want [16384, %d]", detail.Volumes, len(payload))
	}

	// Non-enforcing probe reports CapsEnforced false and dirSize for all folders.
	fq.mu.Lock()
	fq.state = projquota.Status{State: projquota.StateNotEnforced}
	fq.mu.Unlock()
	totalsOff, err := f.store.StoreTotals(f.ctx)
	if err != nil {
		t.Fatalf("StoreTotals unenforced: %v", err)
	}
	if totalsOff.CapsEnforced {
		t.Error("CapsEnforced = true, want false when not enforced")
	}
	if len(totalsOff.Layers) != 1 || totalsOff.Layers[0].Used != uint64(len(payload)) {
		t.Errorf("unenforced layer = %+v, want dirSize=%d", totalsOff.Layers, len(payload))
	}
	volsOff, err := f.store.ListVolumes(f.ctx)
	if err != nil {
		t.Fatalf("ListVolumes unenforced: %v", err)
	}
	if len(volsOff) != 2 || volsOff[0].Used != uint64(len(payload)) {
		t.Errorf("unenforced vols = %+v, want dirSize=%d", volsOff, len(payload))
	}
}

// TestCheckStorageUsageReportsFullFolders validates AC-4: CheckStorageUsage
// returns nil when quotas are not enforced, reports full writable layers
// (Volume == "") and volumes sorted by instance then volume, reports a folder
// from exactly 90% of its limit, and omits folders below that, unlimited, or
// uncapped (id == 0).
func TestCheckStorageUsageReportsFullFolders(t *testing.T) {
	store := openStore(t.TempDir(), nil)
	digestA := "sha256-" + strings.Repeat("a", digestHexLength)
	digestB := "sha256-" + strings.Repeat("b", digestHexLength)

	layerFull := filepath.Join(store.path, layersFolder, "beta", digestA)
	layerOK := filepath.Join(store.path, layersFolder, "alpha", digestB)
	volFull := filepath.Join(store.path, volumesFolder, "alpha", "data")
	volBelow := filepath.Join(store.path, volumesFolder, "alpha", "logs")
	volUncapped := filepath.Join(store.path, volumesFolder, "beta", "scratch")
	for _, dir := range []string{layerFull, layerOK, volFull, volBelow, volUncapped} {
		if err := os.MkdirAll(dir, storeMode); err != nil {
			t.Fatal(err)
		}
	}

	fq := newFakeQuota(projquota.StateNotEnforced)
	fq.projects[layerFull] = 1000
	fq.usage[1000] = projquota.Usage{UsedBytes: 64 << 20, LimitBytes: 64 << 20}
	fq.projects[layerOK] = 1001
	fq.usage[1001] = projquota.Usage{UsedBytes: 32 << 20, LimitBytes: 64 << 20}
	fq.projects[volFull] = 1002
	fq.usage[1002] = projquota.Usage{UsedBytes: 33 << 20, LimitBytes: 32 << 20}
	fq.projects[volBelow] = 1003
	fq.usage[1003] = projquota.Usage{UsedBytes: 10 << 20, LimitBytes: 32 << 20}
	fq.projects[volUncapped] = 0
	store.quota = fq.ops()

	// Not enforced -> nil, nil.
	findings, err := store.CheckStorageUsage()
	if err != nil {
		t.Fatalf("CheckStorageUsage unenforced: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("unenforced findings = %+v, want empty", findings)
	}

	// Enforced -> only full capped folders, sorted by instance then volume.
	fq.mu.Lock()
	fq.state = projquota.Status{State: projquota.StateEnforced}
	fq.mu.Unlock()
	findings, err = store.CheckStorageUsage()
	if err != nil {
		t.Fatalf("CheckStorageUsage enforced: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("findings = %+v, want 2", findings)
	}
	if findings[0].Instance != "alpha" || findings[0].Volume != "data" || findings[0].UsedBytes != 33<<20 || findings[0].LimitBytes != 32<<20 {
		t.Errorf("findings[0] = %+v, want alpha/data full", findings[0])
	}
	if findings[1].Instance != "beta" || findings[1].Volume != "" || findings[1].UsedBytes != 64<<20 || findings[1].LimitBytes != 64<<20 {
		t.Errorf("findings[1] = %+v, want beta layer full", findings[1])
	}

	// A folder is reported from 90% of its cap, to the byte. The kernel
	// releases what a refused write reserved, so usage can stay below the cap
	// while writes fail.
	for _, tc := range []struct {
		name     string
		used     uint64
		limit    uint64
		reported bool
	}{
		{"exactly 90%", 90 << 20, 100 << 20, true},
		{"one byte below 90%", 90<<20 - 1, 100 << 20, false},
		{"first byte above 90% of 1 MiB", 943719, 1 << 20, true},
		{"last byte below 90% of 1 MiB", 943718, 1 << 20, false},
		{"64 KiB below a 1 MiB cap", 1<<20 - 64<<10, 1 << 20, true},
		{"64 KiB below a 2 MiB cap", 2<<20 - 64<<10, 2 << 20, true},
		{"one byte below the cap", 100<<20 - 1, 100 << 20, true},
		{"empty", 0, 1 << 20, false},
		{"half of a limit whose multiples overflow", 1 << 61, 1 << 62, false},
		{"first byte above 90% of the largest limit", 16602069666338596454, math.MaxUint64, true},
		{"last byte below 90% of the largest limit", 16602069666338596453, math.MaxUint64, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nearStore := openStore(t.TempDir(), nil)
			volume := filepath.Join(nearStore.path, volumesFolder, "app", "data")
			if err := os.MkdirAll(volume, storeMode); err != nil {
				t.Fatal(err)
			}
			nearQuota := newFakeQuota(projquota.StateEnforced)
			nearQuota.projects[volume] = 1000
			nearQuota.usage[1000] = projquota.Usage{UsedBytes: tc.used, LimitBytes: tc.limit}
			nearStore.quota = nearQuota.ops()

			got, err := nearStore.CheckStorageUsage()
			if err != nil {
				t.Fatalf("CheckStorageUsage: %v", err)
			}
			var want []container.StorageUsageFinding
			if tc.reported {
				want = []container.StorageUsageFinding{{Instance: "app", Volume: "data", UsedBytes: tc.used, LimitBytes: tc.limit}}
			}
			if !slices.Equal(got, want) {
				t.Errorf("used %d of %d: findings = %+v, want %+v", tc.used, tc.limit, got, want)
			}
		})
	}
}

// usageFixture is a store whose instance app holds writable layers with the
// quota usage a test names, one folder for each, over a fake engine state.
type usageFixture struct {
	store  *Store
	engine *fakeEngine
}

// newUsageFixture builds the fixture: one layer of app for each of layers, in
// the folder of usageDigest of its index, and instances as the configuration.
func newUsageFixture(t *testing.T, instances []configuredInstance, layers ...projquota.Usage) usageFixture {
	t.Helper()
	store := openStore(t.TempDir(), nil)
	store.config = &appliedConfigSnapshot{}
	if err := store.config.apply(t.Context(), configSnapshot{instances: instances}); err != nil {
		t.Fatal(err)
	}
	engine := newFakeEngine()
	store.engine = engine.link()
	fq := newFakeQuota(projquota.StateEnforced)
	id := projectIDBase
	for i, usage := range layers {
		layer := filepath.Join(store.path, layersFolder, "app", digestFolder(mustParseTestDigest(t, usageDigest(i))))
		if err := os.MkdirAll(layer, storeMode); err != nil {
			t.Fatal(err)
		}
		fq.projects[layer] = id
		fq.usage[id] = usage
		id++
	}
	store.quota = fq.ops()
	return usageFixture{store: store, engine: engine}
}

// usageDigest is the image digest of the layer at index i of a usageFixture.
func usageDigest(i int) string {
	return "sha256:" + strings.Repeat(string(rune('a'+i)), digestHexLength)
}

// record writes the generation record of app: the digest of its current layer,
// and the previous one, empty for none.
func (f usageFixture) record(t *testing.T, current, previous string) {
	t.Helper()
	if err := writeFullGeneration(t.Context(), f.engine, "app", generationRecord{
		Reference: "docker.io/library/redis:latest",
		Current:   current,
		Previous:  previous,
	}); err != nil {
		t.Fatal(err)
	}
}

// TestCheckStorageUsageReportsOneLayerPerContainer proves which writable layer
// CheckStorageUsage reports: the current generation's of a configured
// container, and the fullest of one that is not configured. With no generation
// record there is no current layer and no finding, and a record that cannot be
// read is an error when a layer near its cap needs it.
//
// VALIDATES: each finding names a layer its fix acts on.
// PREVENTS: a full previous layer that leads to the command that deletes the
// healthy current one, and one finding for each layer of a removed container.
//
// Method: up to three layers of one container over fake quotas and a fake
// engine state.
func TestCheckStorageUsageReportsOneLayerPerContainer(t *testing.T) {
	configured := []configuredInstance{{name: "app", storageMebibytes: 100}}
	healthy := projquota.Usage{UsedBytes: 10 << 20, LimitBytes: 100 << 20}
	near := projquota.Usage{UsedBytes: 92 << 20, LimitBytes: 100 << 20}
	nearer := projquota.Usage{UsedBytes: 95 << 20, LimitBytes: 100 << 20}
	full := projquota.Usage{UsedBytes: 100 << 20, LimitBytes: 100 << 20}
	larger := func(usage projquota.Usage) []container.StorageUsageFinding {
		return []container.StorageUsageFinding{{Instance: "app", UsedBytes: usage.UsedBytes, LimitBytes: usage.LimitBytes, LargerCapMiB: 200}}
	}
	orphan := func(usage projquota.Usage) []container.StorageUsageFinding {
		return []container.StorageUsageFinding{{Instance: "app", UsedBytes: usage.UsedBytes, LimitBytes: usage.LimitBytes, NoLargerCap: container.NoLargerCapNotConfigured}}
	}
	for _, tc := range []struct {
		name      string
		instances []configuredInstance
		layers    []projquota.Usage
		current   string
		previous  string
		want      []container.StorageUsageFinding
	}{
		{name: "full previous beside a healthy current", instances: configured, layers: []projquota.Usage{full, healthy}, current: usageDigest(1), previous: usageDigest(0)},
		{name: "the same after a rollback", instances: configured, layers: []projquota.Usage{full, healthy}, current: usageDigest(0), previous: usageDigest(1), want: larger(full)},
		{name: "both near their caps", instances: configured, layers: []projquota.Usage{full, near}, current: usageDigest(1), previous: usageDigest(0), want: larger(near)},
		{name: "no generation record", instances: configured, layers: []projquota.Usage{full}},
		{name: "not configured, fullest first", layers: []projquota.Usage{full, near, healthy}, want: orphan(full)},
		{name: "not configured, fullest last", layers: []projquota.Usage{near, nearer, full}, want: orphan(full)},
		{name: "not configured, fullest by its share of the cap", layers: []projquota.Usage{{UsedBytes: 180 << 20, LimitBytes: 200 << 20}, near}, want: orphan(near)},
		{name: "not configured, the same share of two caps", layers: []projquota.Usage{{UsedBytes: 90 << 20, LimitBytes: 100 << 20}, {UsedBytes: 180 << 20, LimitBytes: 200 << 20}}, want: orphan(projquota.Usage{UsedBytes: 180 << 20, LimitBytes: 200 << 20})},
		{name: "not configured, limits whose products overflow", layers: []projquota.Usage{{UsedBytes: 1<<62 - 1, LimitBytes: 1 << 62}, {UsedBytes: 1 << 62, LimitBytes: 1 << 62}}, want: orphan(projquota.Usage{UsedBytes: 1 << 62, LimitBytes: 1 << 62})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newUsageFixture(t, tc.instances, tc.layers...)
			f.store.space = func(string) (diskspace.Blocks, error) {
				return diskspace.Blocks{Total: 1 << 30, Available: 1 << 30, Size: 1}, nil
			}
			if tc.current != "" {
				f.record(t, tc.current, tc.previous)
			}
			got, err := f.store.CheckStorageUsage()
			if err != nil {
				t.Fatalf("CheckStorageUsage: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("findings = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("unreadable record", func(t *testing.T) {
		f := newUsageFixture(t, configured, near)
		if err := f.engine.StatePut(t.Context(), generationKey("app"), []byte("not a record")); err != nil {
			t.Fatal(err)
		}
		got, err := f.store.CheckStorageUsage()
		if err == nil {
			t.Fatalf("findings = %+v with no error, want the unreadable record refused", got)
		}
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Fatalf("error %v is no operator error", err)
		}
		if !strings.Contains(refusal.Problem(), generationKey("app")) {
			t.Errorf("problem %q does not name the key %s", refusal.Problem(), generationKey("app"))
		}
	})

	t.Run("unreadable record of a healthy layer", func(t *testing.T) {
		f := newUsageFixture(t, configured, healthy)
		if err := f.engine.StatePut(t.Context(), generationKey("app"), []byte("not a record")); err != nil {
			t.Fatal(err)
		}
		got, err := f.store.CheckStorageUsage()
		if err != nil {
			t.Fatalf("CheckStorageUsage read a record no layer near its cap needs: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("findings = %+v, want none", got)
		}
	})
}

// TestCheckStorageUsageProposesALargerCap proves the remedy CheckStorageUsage
// gives a writable layer near its cap: twice the configured cap, bounded by the
// configuration's maximum and by the free space above the store's reserve, and
// only when it takes the usage below 90%. Otherwise it names the reason. A
// space that cannot be read never leads to a reason, because a reason leads to
// the command that deletes the container's data. A configured cap the kernel
// does not enforce yet, and that takes the usage below 90%, is the remedy
// itself while the container is held, and there is no finding when it is not.
//
// VALIDATES: the larger cap comes first, and clearing only without one.
// PREVENTS: a proposal that repeats the configured value, that the disk cannot
// hold, or that leaves the warning in place.
//
// Method: one layer over fake quotas, a fake filesystem of 1 GiB, whose reserve
// is 64 MiB, and a configuration of the test's own.
func TestCheckStorageUsageProposesALargerCap(t *testing.T) {
	const plenty = 1 << 30
	const reserve = 64 << 20
	unreadable := errors.New("input/output error")
	for _, tc := range []struct {
		name       string
		used       uint64
		limit      uint64
		configured uint32
		// unset is a configured container whose snapshot holds no storage.
		unset    bool
		held     bool
		free     uint64
		spaceErr error
		// silent is no finding at all.
		silent  bool
		pending uint32
		larger  uint32
		reason  container.NoLargerCap
	}{
		{name: "twice the cap", used: 92 << 20, limit: 100 << 20, configured: 100, free: plenty, larger: 200},
		{name: "twice a cap of 1 MiB", used: 1 << 20, limit: 1 << 20, configured: 1, free: plenty, larger: 2},
		{name: "cap lowered under the data", used: 95 << 20, limit: 10 << 20, configured: 10, free: plenty, larger: 160},
		{name: "cap lowered under the data, little free space", used: 95 << 20, limit: 10 << 20, configured: 10, free: reserve + 20<<20, larger: 115},
		{name: "configured cap not applied yet, held", used: 92 << 20, limit: 100 << 20, configured: 200, held: true, free: plenty, pending: 200},
		{name: "configured cap not applied yet, not held", used: 100 << 20, limit: 100 << 20, configured: 200, free: plenty, silent: true},
		{name: "configured maximum not applied yet, held", used: 92 << 20, limit: 100 << 20, configured: 1048576, held: true, free: plenty, pending: 1048576},
		{name: "configured maximum not applied yet, not held", used: 100 << 20, limit: 100 << 20, configured: 1048576, free: plenty, silent: true},
		{name: "configured cap not applied yet, held, no free space", used: 92 << 20, limit: 100 << 20, configured: 200, held: true, free: reserve, pending: 200},
		{name: "configured cap not applied yet, not held, no free space", used: 100 << 20, limit: 100 << 20, configured: 200, free: reserve, silent: true},
		{name: "default cap not applied yet, held", used: 92 << 20, limit: 100 << 20, unset: true, held: true, free: plenty, pending: 256},
		{name: "configured cap leaves exactly 90%, held", used: 90 << 20, limit: 95 << 20, configured: 100, held: true, free: plenty, larger: 200},
		{name: "configured cap leaves exactly 90%, not held", used: 90 << 20, limit: 95 << 20, configured: 100, free: plenty, larger: 200},
		{name: "configured cap leaves just below 90%, held", used: 90<<20 - 1, limit: 95 << 20, configured: 100, held: true, free: plenty, pending: 100},
		{name: "configured cap leaves 90% and free space reaches only it", used: 92 << 20, limit: 95 << 20, configured: 100, held: true, free: reserve + 5<<20, reason: container.NoLargerCapNoSpace},
		{name: "configured cap below the kernel limit", used: 92 << 20, limit: 100 << 20, configured: 50, held: true, free: plenty, larger: 200},
		{name: "applied cap, held", used: 92 << 20, limit: 100 << 20, configured: 100, held: true, free: plenty, larger: 200},
		{name: "twice the default cap", used: 240 << 20, limit: 256 << 20, unset: true, free: plenty, larger: 512},
		{name: "maximum below twice the cap", used: 600000 << 20, limit: 600000 << 20, configured: 600000, spaceErr: unreadable, larger: 1048576},
		{name: "cap at the maximum", used: 1048576 << 20, limit: 1048576 << 20, configured: 1048576, free: plenty, reason: container.NoLargerCapMaximum},
		{name: "maximum still leaves 90%", used: 1000000 << 20, limit: 1000000 << 20, configured: 1000000, free: plenty, reason: container.NoLargerCapMaximum},
		{name: "free space bounds the cap", used: 92 << 20, limit: 100 << 20, configured: 100, free: reserve + 50<<20, larger: 150},
		{name: "free space rounds down to whole MiB", used: 92 << 20, limit: 100 << 20, configured: 100, free: reserve + 51<<20 - 1, larger: 150},
		{name: "no free space above the reserve", used: 92 << 20, limit: 100 << 20, configured: 100, free: reserve, reason: container.NoLargerCapNoSpace},
		{name: "free space below the reserve", used: 92 << 20, limit: 100 << 20, configured: 100, free: reserve - 1, reason: container.NoLargerCapNoSpace},
		{name: "free space leaves exactly 90%", used: 99 << 20, limit: 100 << 20, configured: 100, free: reserve + 10<<20, reason: container.NoLargerCapNoSpace},
		{name: "free space leaves just below 90%", used: 99 << 20, limit: 100 << 20, configured: 100, free: reserve + 11<<20, larger: 111},
		{name: "container not configured", used: 92 << 20, limit: 100 << 20, free: plenty, reason: container.NoLargerCapNotConfigured},
		{name: "free space unreadable", used: 92 << 20, limit: 100 << 20, configured: 100, spaceErr: unreadable, larger: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var instances []configuredInstance
			if tc.configured > 0 || tc.unset {
				instances = []configuredInstance{{name: "app", storageMebibytes: tc.configured}}
			}
			f := newUsageFixture(t, instances, projquota.Usage{UsedBytes: tc.used, LimitBytes: tc.limit})
			f.record(t, usageDigest(0), "")
			f.store.space = func(string) (diskspace.Blocks, error) {
				return diskspace.Blocks{Total: 1 << 30, Available: tc.free, Size: 1}, tc.spaceErr
			}
			if tc.held {
				release := f.store.Hold("app", container.Ready{Digest: usageDigest(0)})
				defer release()
			}

			got, err := f.store.CheckStorageUsage()
			if err != nil {
				t.Fatalf("CheckStorageUsage: %v", err)
			}
			want := []container.StorageUsageFinding{{
				Instance: "app", UsedBytes: tc.used, LimitBytes: tc.limit,
				PendingCapMiB: tc.pending, LargerCapMiB: tc.larger, NoLargerCap: tc.reason,
			}}
			if tc.silent {
				want = nil
			}
			if !slices.Equal(got, want) {
				t.Errorf("findings = %+v, want %+v", got, want)
			}
		})
	}
}
