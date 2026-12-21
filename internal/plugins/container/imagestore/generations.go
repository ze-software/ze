// Design: docs/architecture/container/image-store.md -- generations: update, rollback, retention and layer clear
// Related: state.go -- generationRecord, readGeneration, writeFullGeneration
// Related: fetch.go -- enqueueFetch, serialized fetch queue
// Related: delete.go -- moveToStagingAndRemove

package imagestore

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/plugins/container/registry"
)

// Staging prefixes for layer operations.
const (
	stagedLayerRetentionPrefix = "layer-retention-"
	stagedLayerClearPrefix     = "layer-clear-"
)

// fetchSync runs reference through the store's serialized fetch queue and
// waits until the fetch completes or ctx ends, without the 20-second
// answerWait cutoff used by FetchImage.
func (s *Store) fetchSync(ctx context.Context, reference registry.Reference) (container.FetchAnswer, error) {
	job, err := s.enqueueFetch(ctx, reference)
	if err != nil {
		return container.FetchAnswer{}, err
	}
	select {
	case <-job.done:
		if job.err != nil {
			return container.FetchAnswer{}, operatorError(job.err)
		}
		return job.answer, nil
	case <-ctx.Done():
		return container.FetchAnswer{}, opererr.Wrap(ctx.Err(),
			"the fetch of image "+reference.String()+" was stopped before it finished",
			"the checked blobs stay, and the next attempt downloads only the others",
			container.FixFetch(reference.String()),
		)
	}
}

// UpdateImage resolves instance's configured reference again through the
// serialized fetch queue, transitions current to previous when the digest
// changed, writes the generation record before restarting the container, and
// removes the displaced third-generation writable layer.
//
// Image deletion for the displaced previous generation is left to
// DeleteImage and DeleteAllImages because container.EngineClient exposes
// StateGet and StatePut without StateList, so retention cannot enumerate all
// bindings to prove nothing still names the displaced image digest.
func (s *Store) UpdateImage(ctx context.Context, instance string) (container.UpdateAnswer, error) {
	if err := checkInstance(instance); err != nil {
		return container.UpdateAnswer{}, err
	}
	cfg, configured := s.config.configuredInstanceByName(instance)
	if !configured {
		return container.UpdateAnswer{}, unconfiguredInstance(instance, "update container image")
	}
	ref, err := configuredReference(instance, cfg.reference)
	if err != nil {
		return container.UpdateAnswer{}, err
	}
	engine, err := s.engine.engine()
	if err != nil {
		return container.UpdateAnswer{}, err
	}
	if s.notices == nil {
		return container.UpdateAnswer{}, noRuntimeNotices("update container image")
	}
	gen, recorded, err := readGeneration(ctx, engine, instance)
	if err != nil {
		return container.UpdateAnswer{}, err
	}
	fetched, err := s.fetchSync(ctx, ref)
	if err != nil {
		return container.UpdateAnswer{}, err
	}
	newDigest, err := registry.ParseDigest(fetched.Digest)
	if err != nil {
		return container.UpdateAnswer{}, opererr.Wrap(err,
			"container "+instance+": the fetched image digest could not be read",
			"the store requires a valid sha256 digest before updating the generation record",
			container.FixShowImageList,
		)
	}
	if recorded {
		if newDigest == gen.current {
			current := gen.current.String()
			return container.UpdateAnswer{
				Name:           instance,
				PreviousDigest: current,
				Digest:         current,
				Changed:        false,
				Restarted:      false,
			}, nil
		}
		if gen.hasPrevious {
			if newDigest == gen.previous {
				return container.UpdateAnswer{}, opererr.New(
					"container "+instance+" was not updated: "+ref.String()+" resolves to "+newDigest.String()+", which is its retained previous generation",
					"that generation already has its own writable layer with prior writes, so replacing it silently would lose them",
					"ze update container image rollback name "+instance,
				)
			}
		}
	}
	oldCurrent := ""
	oldPrevious := ""
	if recorded {
		oldCurrent = gen.current.String()
		if gen.hasPrevious {
			oldPrevious = gen.previous.String()
		}
	}
	events := appendGenerationEvent(gen.events, generationEvent{
		Time:      time.Now().UTC(),
		Action:    generationActionUpdate,
		From:      oldCurrent,
		To:        newDigest.String(),
		Reference: ref.String(),
	})
	record := generationRecord{
		Reference: ref.String(),
		Current:   newDigest.String(),
		Previous:  oldCurrent,
		Events:    events,
	}
	// Write the generation record BEFORE restarting so a crash between the two
	// starts into the new generation.
	if err := writeFullGeneration(ctx, engine, instance, record); err != nil {
		return container.UpdateAnswer{}, err
	}
	if err := s.notices.RestartOnNewGeneration(ctx, instance); err != nil {
		return container.UpdateAnswer{}, err
	}
	s.removeDisplacedLayer(instance, oldPrevious, newDigest.String(), oldCurrent)
	return container.UpdateAnswer{
		Name:           instance,
		PreviousDigest: oldCurrent,
		Digest:         newDigest.String(),
		Changed:        true,
		Restarted:      true,
	}, nil
}

// removeDisplacedLayer deletes layers/<instance>/<oldPrevious> via staging
// when it is distinct from newDigest and oldCurrent and not held. A cleanup
// failure is logged at WARN rather than failing the completed update.
func (s *Store) removeDisplacedLayer(instance, oldPrevious, newDigest, oldCurrent string) {
	if oldPrevious == "" {
		return
	}
	if oldPrevious == newDigest {
		return
	}
	if oldPrevious == oldCurrent {
		return
	}
	if s.isLayerHeld(instance, oldPrevious) {
		return
	}
	prevDigest, err := registry.ParseDigest(oldPrevious)
	if err != nil {
		storeLog().Warn("container: displaced generation digest could not be parsed for layer retention",
			"instance", instance, "digest", oldPrevious, "error", err, "code", container.CodeStoreUnwritable)
		return
	}
	rel := filepath.Join(layersFolder, instance, digestFolder(prevDigest))
	if err := s.withRoot(func(root *storeRoot) error {
		_, removeErr := moveToStagingAndRemove(root, rel, stagedLayerRetentionPrefix)
		return removeErr
	}); err != nil {
		storeLog().Warn("container: displaced generation layer could not be removed",
			"instance", instance, "digest", oldPrevious, "error", err, "code", container.CodeStoreUnwritable)
	}
}

// RollbackImage swaps the current and previous generations of instance, writes
// the updated generation record before restarting, and restarts the container.
func (s *Store) RollbackImage(ctx context.Context, instance string) (container.RollbackAnswer, error) {
	if err := checkInstance(instance); err != nil {
		return container.RollbackAnswer{}, err
	}
	if _, configured := s.config.configuredInstanceByName(instance); !configured {
		return container.RollbackAnswer{}, unconfiguredInstance(instance, "update container image rollback")
	}
	engine, err := s.engine.engine()
	if err != nil {
		return container.RollbackAnswer{}, err
	}
	if s.notices == nil {
		return container.RollbackAnswer{}, noRuntimeNotices("update container image rollback")
	}
	gen, recorded, err := readGeneration(ctx, engine, instance)
	if err != nil {
		return container.RollbackAnswer{}, err
	}
	if !recorded {
		return container.RollbackAnswer{}, noPreviousGeneration(instance)
	}
	if !gen.hasPrevious {
		return container.RollbackAnswer{}, noPreviousGeneration(instance)
	}
	ref, err := registry.ParseReference(gen.reference)
	if err != nil {
		return container.RollbackAnswer{}, stateMalformed(generationKey(instance), err)
	}
	err = s.withRoot(func(root *storeRoot) error {
		_, markErr := root.readMark(gen.previous)
		if errors.Is(markErr, errNoMark) {
			pinned := ref.Registry() + "/" + ref.Repository() + "@" + gen.previous.String()
			return opererr.New(
				"container "+instance+" cannot be rolled back: its previous image "+gen.previous.String()+" is no longer in the store",
				"the store requires the complete image folder before switching back",
				container.FixFetch(pinned),
			)
		}
		return markErr
	})
	if err != nil {
		return container.RollbackAnswer{}, err
	}
	oldCurrent := gen.current.String()
	oldPrev := gen.previous.String()
	events := appendGenerationEvent(gen.events, generationEvent{
		Time:      time.Now().UTC(),
		Action:    generationActionRollback,
		From:      oldCurrent,
		To:        oldPrev,
		Reference: gen.reference,
	})
	record := generationRecord{
		Reference: gen.reference,
		Current:   oldPrev,
		Previous:  oldCurrent,
		Events:    events,
	}
	// Write the generation record BEFORE restarting so a crash between the two
	// starts into the rolled-back generation.
	if err := writeFullGeneration(ctx, engine, instance, record); err != nil {
		return container.RollbackAnswer{}, err
	}
	if err := s.notices.RestartOnNewGeneration(ctx, instance); err != nil {
		return container.RollbackAnswer{}, err
	}
	return container.RollbackAnswer{
		Name:           instance,
		PreviousDigest: oldCurrent,
		Digest:         oldPrev,
		Restarted:      true,
	}, nil
}

// ClearLayer empties the writable layer of instance. For a configured
// container, it stops the container (waiting for Hold release), moves
// layers/<instance>/<current> into staging and removes it, recreates an empty
// folder with mode 0700, reapplies its configured storage cap when project
// quotas are enforced, leaves volumes untouched, and restarts the container if
// it was running. For an unconfigured (orphan) container, it removes
// layers/<instance> if unheld and creates no folder.
func (s *Store) ClearLayer(ctx context.Context, instance string) (container.ClearAnswer, error) {
	if err := checkInstance(instance); err != nil {
		return container.ClearAnswer{}, err
	}
	cfg, configured := s.config.configuredInstanceByName(instance)
	// refuse-by-default: guards container.ImageOperations -- orphan containers absent from config intentionally clear layers/<instance> without recreating a folder or restarting.
	if !configured {
		if s.isInstanceHeld(instance) {
			return container.ClearAnswer{}, opererr.New(
				"the writable layer of container "+instance+" cannot be cleared: the container is still running",
				"a running container holds its writable layer until cleanup finishes",
				"ze show container list",
			)
		}
		var existed bool
		err := s.withRoot(func(root *storeRoot) error {
			var removeErr error
			existed, removeErr = moveToStagingAndRemove(root, filepath.Join(layersFolder, instance), stagedLayerClearPrefix)
			return removeErr
		})
		if err != nil {
			return container.ClearAnswer{}, err
		}
		return container.ClearAnswer{Name: instance, Cleared: existed, Restarted: false}, nil
	}
	storageMiB := cfg.storageMebibytes
	if storageMiB == 0 {
		storageMiB = storageSizeMiBDefault
	}
	engine, err := s.engine.engine()
	if err != nil {
		return container.ClearAnswer{}, err
	}
	if s.notices == nil {
		return container.ClearAnswer{}, noRuntimeNotices("clear container layer")
	}
	gen, recorded, err := readGeneration(ctx, engine, instance)
	if err != nil {
		return container.ClearAnswer{}, err
	}
	var cleared bool
	restarted, err := s.notices.WithStoppedInstance(ctx, instance, func() error {
		if !recorded {
			return nil
		}
		rel := filepath.Join(layersFolder, instance, digestFolder(gen.current))
		var layerPath string
		if rootErr := s.withRoot(func(root *storeRoot) error {
			if _, removeErr := moveToStagingAndRemove(root, rel, stagedLayerClearPrefix); removeErr != nil {
				return removeErr
			}
			var mkdirErr error
			layerPath, mkdirErr = root.makeWritableFolder(instance, gen.current)
			return mkdirErr
		}); rootErr != nil {
			return rootErr
		}
		// Apply the cap outside withRoot so no store FD is held across state RPCs.
		if capErr := s.applyFolderCap(ctx, engine, layerPath, instance, "", storageMiB); capErr != nil {
			return capErr
		}
		cleared = true
		return nil
	})
	if err != nil {
		return container.ClearAnswer{}, err
	}
	return container.ClearAnswer{Name: instance, Cleared: cleared, Restarted: restarted}, nil
}

func unconfiguredInstance(instance, operation string) error {
	return opererr.New(
		operation+" was not run: container "+instance+" is not configured",
		"the command updates or rolls back a configured container's image",
		"set container instance "+instance+" image REFERENCE",
	)
}

func configuredReference(instance, text string) (registry.Reference, error) {
	fix := "set container instance " + instance + " image REFERENCE"
	if text == "" {
		return registry.Reference{}, opererr.New(
			"container "+instance+": its configuration names no image",
			"the store resolves a container by the image reference its configuration names",
			fix,
		)
	}
	ref, err := registry.ParseReference(text)
	if err != nil {
		return registry.Reference{}, opererr.Wrap(err,
			"container "+instance+": its image reference is not one the store can complete",
			"a reference is an optional registry host, a repository in lower case, and a tag or a digest",
			fix,
		)
	}
	return ref, nil
}

func noPreviousGeneration(instance string) error {
	return opererr.New(
		"container "+instance+" cannot be rolled back: no previous generation exists",
		"rollback returns a container to the image it ran before its last update",
		"ze update container image name "+instance,
	)
}

func noRuntimeNotices(operation string) error {
	return opererr.New(
		operation+" was not run: the store has no runtime notice receiver",
		"the store needs the supervisor to stop and restart containers safely",
		container.FixShowDoctor,
	)
}
