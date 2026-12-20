//go:build linux

// Design: docs/architecture/container/image-store.md -- generations: update, rollback, retention and layer clear

package imagestore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/plugins/container/registry"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

// genNotices records restart and stop-work-restart calls along with the
// generation digest observed in the state store at the moment restart ran.
type genNotices struct {
	mu            sync.Mutex
	engine        *fakeEngine
	instance      string
	restarts      []string
	digestAtStart []string
	stoppedWork   []string
	wasRunning    bool
	present       []string
}

func (n *genNotices) ImagePresent(_ context.Context, reference string) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.present = append(n.present, reference)
	return nil
}

func (n *genNotices) RestartOnNewGeneration(ctx context.Context, instance string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.restarts = append(n.restarts, instance)
	if n.engine != nil {
		gen, recorded, err := readGeneration(ctx, n.engine, instance)
		if err == nil && recorded {
			n.digestAtStart = append(n.digestAtStart, gen.current.String())
		}
	}
	return nil
}

func (n *genNotices) StopThenStart(context.Context, string) error {
	return nil
}

func (n *genNotices) WithStoppedInstance(_ context.Context, instance string, work func() error) (bool, error) {
	n.mu.Lock()
	n.stoppedWork = append(n.stoppedWork, instance)
	running := n.wasRunning
	n.mu.Unlock()
	if err := work(); err != nil {
		return false, err
	}
	return running, nil
}

func newGenFixture(t *testing.T) (fetchFixture, *genNotices, *appliedConfigSnapshot) {
	t.Helper()
	const (
		instance   = "web"
		repository = "app/web"
		tag        = "latest"
	)
	f := newFetchFixture(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	notices := &genNotices{engine: f.engine, instance: instance, wasRunning: true}
	cfg := &appliedConfigSnapshot{}
	f.store.notices = notices
	f.store.config = cfg
	ref := f.registry.Host() + "/" + repository + ":" + tag
	_ = cfg.apply(context.Background(), configSnapshot{
		instances: []configuredInstance{{
			name:             instance,
			reference:        ref,
			storageMebibytes: storageSizeMiBDefault,
		}},
	})
	return f, notices, cfg
}

func mustParseTestDigest(t *testing.T, text string) registry.Digest {
	t.Helper()
	d, err := registry.ParseDigest(text)
	if err != nil {
		t.Fatalf("parse digest %s: %v", text, err)
	}
	return d
}

// TestUpdateWritesGenerationBeforeRestartAndRetention proves AC-11 and AC-12:
// updating to a new digest writes the generation record before calling
// RestartOnNewGeneration, updating to the current digest does not restart,
// updating to the retained previous digest is refused naming rollback, and
// advancing to a third generation removes the displaced first layer.
func TestUpdateWritesGenerationBeforeRestartAndRetention(t *testing.T) {
	f, notices, _ := newGenFixture(t)
	genA := f.put(t, "app/web", "latest", "version-a\n")

	if _, err := f.store.FetchImage(f.ctx, genA.reference); err != nil {
		t.Fatalf("fetch genA: %v", err)
	}
	if _, err := f.store.Resolve(f.ctx, container.ResolveRequest{Instance: "web", Reference: genA.reference}); err != nil {
		t.Fatalf("resolve genA: %v", err)
	}
	layerA := filepath.Join(f.store.path, layersFolder, "web", digestFolder(mustParseTestDigest(t, genA.digest)))
	if err := os.WriteFile(filepath.Join(layerA, "write-a"), []byte("a"), 0o600); err != nil {
		t.Fatalf("write marker in layerA: %v", err)
	}

	// Update to same digest: unchanged, no restart (AC-12).
	same, err := f.store.UpdateImage(f.ctx, "web")
	if err != nil {
		t.Fatalf("update unchanged: %v", err)
	}
	if same.Changed || same.Restarted || same.Digest != genA.digest || same.PreviousDigest != genA.digest {
		t.Fatalf("unchanged answer = %+v, want unchanged at %s", same, genA.digest)
	}
	if len(notices.restarts) != 0 {
		t.Fatalf("restarts = %v, want none on unchanged update", notices.restarts)
	}

	// Update to B: writes generation BEFORE restart (AC-11).
	genB := f.put(t, "app/web", "latest", "version-b\n")
	updatedB, err := f.store.UpdateImage(f.ctx, "web")
	if err != nil {
		t.Fatalf("update to genB: %v", err)
	}
	if !updatedB.Changed || !updatedB.Restarted || updatedB.PreviousDigest != genA.digest || updatedB.Digest != genB.digest {
		t.Fatalf("updateB answer = %+v, want %s -> %s", updatedB, genA.digest, genB.digest)
	}
	if !slices.Equal(notices.digestAtStart, []string{genB.digest}) {
		t.Fatalf("digest observed during restart = %v, want [%s]", notices.digestAtStart, genB.digest)
	}

	// Update when tag resolves back to previous (A): refused naming rollback (AC-12).
	genABack := f.put(t, "app/web", "latest", "version-a\n")
	if genABack.digest != genA.digest {
		t.Fatalf("re-published version-a has digest %s, want %s", genABack.digest, genA.digest)
	}
	_, err = f.store.UpdateImage(f.ctx, "web")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("update to previous answered %v, want opererr", err)
	}
	wantRollbackFix := "ze update container image rollback name web"
	if refusal.Fix() != wantRollbackFix {
		t.Errorf("fix = %q, want %q", refusal.Fix(), wantRollbackFix)
	}

	// Update to C: displaces layer A (retention).
	genC := f.put(t, "app/web", "latest", "version-c\n")
	if _, err := f.store.UpdateImage(f.ctx, "web"); err != nil {
		t.Fatalf("update to genC: %v", err)
	}
	if _, statErr := os.Lstat(layerA); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("displaced layer A still exists after genC update: %v", statErr)
	}
	gen, recorded, err := readGeneration(f.ctx, f.engine, "web")
	if err != nil || !recorded {
		t.Fatalf("readGeneration: %v (recorded=%v)", err, recorded)
	}
	if gen.current.String() != genC.digest || gen.previous.String() != genB.digest || !gen.hasPrevious {
		t.Fatalf("generation after genC = %+v, want current=%s previous=%s", gen, genC.digest, genB.digest)
	}
}

// TestRollbackImageAndRefusals proves rollback swaps current and previous,
// writes before restart, refuses when no previous exists, and refuses when the
// previous image folder was lost.
func TestRollbackImageAndRefusals(t *testing.T) {
	f, notices, _ := newGenFixture(t)
	genA := f.put(t, "app/web", "latest", "a\n")
	if _, err := f.store.FetchImage(f.ctx, genA.reference); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Resolve(f.ctx, container.ResolveRequest{Instance: "web", Reference: genA.reference}); err != nil {
		t.Fatal(err)
	}

	// Rollback with no previous generation is refused.
	if _, err := f.store.RollbackImage(f.ctx, "web"); err == nil {
		t.Fatal("rollback succeeded with no previous generation")
	}

	genB := f.put(t, "app/web", "latest", "b\n")
	if _, err := f.store.UpdateImage(f.ctx, "web"); err != nil {
		t.Fatal(err)
	}
	notices.mu.Lock()
	notices.digestAtStart = nil
	notices.mu.Unlock()

	rolled, err := f.store.RollbackImage(f.ctx, "web")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolled.PreviousDigest != genB.digest || rolled.Digest != genA.digest || !rolled.Restarted {
		t.Fatalf("rollback answer = %+v, want %s -> %s restarted", rolled, genB.digest, genA.digest)
	}
	if !slices.Equal(notices.digestAtStart, []string{genA.digest}) {
		t.Fatalf("digest observed during rollback restart = %v, want [%s]", notices.digestAtStart, genA.digest)
	}

	// Remove previous (genB) image folder and verify rollback refuses naming fetch by digest.
	if err := os.RemoveAll(filepath.Join(f.store.path, imagesFolder, digestFolder(mustParseTestDigest(t, genB.digest)))); err != nil {
		t.Fatal(err)
	}
	_, err = f.store.RollbackImage(f.ctx, "web")
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("rollback with lost previous answered %v, want opererr", err)
	}
	if !strings.Contains(refusal.Fix(), "@"+genB.digest) {
		t.Errorf("rollback lost previous fix %q does not name pinned digest %s", refusal.Fix(), genB.digest)
	}
}

// TestGenerationSwitchAndEventCap proves switching image references in Resolve
// transitions current to previous with a switch event, and generation history
// is capped at the newest 20 events.
func TestGenerationSwitchAndEventCap(t *testing.T) {
	f := newResolveFixture(t)
	first := f.plant(t, configurationJSON(t, map[string]any{"Cmd": []string{"first"}}), true)
	second := f.plant(t, configurationJSON(t, map[string]any{"Cmd": []string{"second"}}), true)
	f.bind(t, "redis", first)
	f.ready(t, testInstance, "redis")

	f.bind(t, "nginx", second)
	f.ready(t, testInstance, "nginx")

	gen, recorded, err := readGeneration(context.Background(), f.engine, testInstance)
	if err != nil || !recorded {
		t.Fatalf("readGeneration: %v (recorded=%v)", err, recorded)
	}
	if !gen.hasPrevious || gen.previous != first || gen.current != second {
		t.Fatalf("after switch gen = %+v, want previous=%s current=%s", gen, first, second)
	}
	if len(gen.events) != 2 || gen.events[0].Action != generationActionStart || gen.events[1].Action != generationActionSwitch {
		t.Fatalf("events = %+v, want [start, switch]", gen.events)
	}

	// Verify old record without previous/events decodes cleanly.
	oldJSON, err := json.Marshal(map[string]string{"reference": redisWhole, "current": first.String()})
	if err != nil {
		t.Fatal(err)
	}
	f.engine.state[generationKey("legacy")] = oldJSON
	legacyGen, ok, err := readGeneration(context.Background(), f.engine, "legacy")
	if err != nil || !ok || legacyGen.hasPrevious || legacyGen.current != first {
		t.Fatalf("legacy record = %+v (ok=%v, err=%v)", legacyGen, ok, err)
	}

	// Verify 20-event cap keeps newest 20.
	var events []generationEvent
	for i := range 25 {
		events = append(events, generationEvent{
			Time:      time.Now().UTC(),
			Action:    generationActionUpdate,
			To:        second.String(),
			Reference: redisWhole,
			From:      first.String(),
		})
		_ = i
	}
	events[0].Action = "oldest"
	events[24].Action = "newest"
	if err := writeFullGeneration(context.Background(), f.engine, testInstance, generationRecord{
		Reference: redisWhole,
		Current:   second.String(),
		Previous:  first.String(),
		Events:    events,
	}); err != nil {
		t.Fatal(err)
	}
	capped, ok, err := readGeneration(context.Background(), f.engine, testInstance)
	if err != nil || !ok {
		t.Fatalf("readGeneration capped: %v (ok=%v)", err, ok)
	}
	if len(capped.events) != generationEventsMax {
		t.Fatalf("events len = %d, want %d", len(capped.events), generationEventsMax)
	}
	if capped.events[len(capped.events)-1].Action != "newest" {
		t.Fatalf("last event action = %q, want newest", capped.events[len(capped.events)-1].Action)
	}
}

// TestClearLayerConfiguredAndOrphan proves AC-14: clearing a configured
// container's layer restarts it on an empty layer leaving volumes untouched,
// and clearing an unconfigured orphan container removes its layer folder with
// no folder recreated and no restart.
func TestClearLayerConfiguredAndOrphan(t *testing.T) {
	f, notices, _ := newGenFixture(t)
	img := f.put(t, "app/web", "latest", "data\n")
	if _, err := f.store.FetchImage(f.ctx, img.reference); err != nil {
		t.Fatal(err)
	}
	readyAnswer, err := f.store.Resolve(f.ctx, container.ResolveRequest{
		Instance:  "web",
		Reference: img.reference,
		Volumes:   []container.VolumeRequest{{Name: "data", Destination: "/data", SizeMebibytes: 64}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ready, ok := readyAnswer.(container.Ready)
	if !ok {
		t.Fatalf("Resolve returned %T, want container.Ready", readyAnswer)
	}
	layerFile := filepath.Join(ready.WritableFolder, "scratch")
	volFile := filepath.Join(ready.Volumes[0].Folder, "keep")
	if err := os.WriteFile(layerFile, []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(volFile, []byte("stay"), 0o600); err != nil {
		t.Fatal(err)
	}

	cleared, err := f.store.ClearLayer(f.ctx, "web")
	if err != nil {
		t.Fatalf("clear configured layer: %v", err)
	}
	if !cleared.Cleared || !cleared.Restarted || cleared.Name != "web" {
		t.Fatalf("clear answer = %+v, want cleared & restarted", cleared)
	}
	if _, statErr := os.Lstat(layerFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("layer file still present after clear: %v", statErr)
	}
	if info, statErr := os.Lstat(ready.WritableFolder); statErr != nil || !info.IsDir() {
		t.Errorf("writable folder not recreated: %v", statErr)
	}
	if got, readErr := os.ReadFile(volFile); readErr != nil || string(got) != "stay" {
		t.Errorf("volume file changed after layer clear: %q (%v)", got, readErr)
	}

	// Orphan container layer is removed without recreating any folder or restarting.
	orphanDir := filepath.Join(f.store.path, layersFolder, "old-app", digestFolder(mustParseTestDigest(t, img.digest)))
	if err := os.MkdirAll(orphanDir, storeMode); err != nil {
		t.Fatal(err)
	}
	notices.mu.Lock()
	before := len(notices.stoppedWork)
	notices.mu.Unlock()
	orphanCleared, err := f.store.ClearLayer(f.ctx, "old-app")
	if err != nil {
		t.Fatalf("clear orphan layer: %v", err)
	}
	if !orphanCleared.Cleared || orphanCleared.Restarted {
		t.Fatalf("orphan clear answer = %+v, want cleared=true restarted=false", orphanCleared)
	}
	if _, statErr := os.Lstat(filepath.Join(f.store.path, layersFolder, "old-app")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("orphan layer folder still exists after clear: %v", statErr)
	}
	notices.mu.Lock()
	after := len(notices.stoppedWork)
	notices.mu.Unlock()
	if after != before {
		t.Errorf("WithStoppedInstance called for orphan clear")
	}
}
