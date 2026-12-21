// Design: docs/architecture/container/image-store.md -- resolve: the store's answer to the runtime
// Related: state.go -- the binding and the generation record resolve reads
// Related: imageconfig.go -- the image configuration the ready answer carries
// Related: publish.go -- the completion mark that proves an image folder whole

package imagestore

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/plugins/container/registry"
)

// pathForbidden holds the characters the runtime refuses in a folder it
// mounts, because the overlay's option syntax splits on them. A container
// name becomes a folder name, so it carries none of them.
const pathForbidden = ",:\\"

// Resolve answers Ready or Absent for one container.
//
// The digest a container runs is decided once: at its first start on an
// image of the store, the digest its reference's binding names is recorded
// as its current generation, and from then on that record decides, not the
// binding, so a re-fetch of a tag that moved changes nothing until an update
// runs. A config that names another reference starts a new generation on the
// digest that reference is bound to.
//
// An image no binding names is Absent with what the fetch queue knows of it.
// A digest whose folder the store no longer holds, or holds without its
// completion mark, is Absent too, never an error: a fetch brings it back.
//
// Writable layers and declared volumes are created with mode 0700 and capped
// with Linux ext4 project quotas when the store filesystem enforces them.
// StorageMebibytes and VolumeRequest.SizeMebibytes default to 256 MiB and
// 64 MiB respectively when zero.
func (s *Store) Resolve(ctx context.Context, request container.ResolveRequest) (container.Resolution, error) {
	if err := checkInstance(request.Instance); err != nil {
		return nil, err
	}
	for _, vol := range request.Volumes {
		if err := checkVolume(request.Instance, vol.Name); err != nil {
			return nil, err
		}
	}
	reference, err := requestReference(request)
	if err != nil {
		return nil, err
	}
	engine, err := s.engine.engine()
	if err != nil {
		return nil, err
	}
	storageMiB := request.StorageMebibytes
	if storageMiB == 0 {
		storageMiB = storageSizeMiBDefault
	}
	generation, recorded, err := readGeneration(ctx, engine, request.Instance)
	if err != nil {
		return nil, err
	}
	if recorded {
		// A record of another reference is a config that names another
		// image: the new reference's binding decides, transitioning the old
		// current digest to previous.
		if generation.reference == reference.String() {
			return s.resolveRecorded(ctx, engine, request.Instance, reference, generation.current, storageMiB, request.Volumes)
		}
	}
	return s.resolveBound(ctx, engine, request.Instance, reference, storageMiB, request.Volumes, generation, recorded)
}

// resolveRecorded answers the generation the container's record decides. A
// recorded digest the store lost is fetched back by digest: the tag may name
// another digest by now, and the record, not the tag, decides.
func (s *Store) resolveRecorded(ctx context.Context, engine container.EngineClient, instance string, reference registry.Reference, digest registry.Digest, storageMiB uint32, volumes []container.VolumeRequest) (container.Resolution, error) {
	ready, present, err := s.readyAnswer(ctx, engine, instance, digest, storageMiB, volumes)
	if err != nil {
		return nil, err
	}
	if present {
		return ready, nil
	}
	pinned := reference.Registry() + "/" + reference.Repository() + "@" + digest.String()
	return container.Absent{
		Reference: reference.String(),
		Reason:    container.AbsentImageLost,
		Detail: "container " + instance + " runs image " + digest.String() +
			" by its generation record, and the store no longer holds it whole: " + container.FixFetch(pinned),
	}, nil
}

// resolveBound answers the digest the reference's binding names, and records
// it as the container's current generation before the container starts. When
// priorRecorded is true, the config switched to a different image reference,
// so the prior current digest becomes previous and a switch event is recorded.
func (s *Store) resolveBound(ctx context.Context, engine container.EngineClient, instance string, reference registry.Reference, storageMiB uint32, volumes []container.VolumeRequest, prior recordedGeneration, priorRecorded bool) (container.Resolution, error) {
	digest, bound, err := readBinding(ctx, engine, reference)
	if err != nil {
		return nil, err
	}
	if !bound {
		return s.unbound(reference), nil
	}
	ready, present, err := s.readyAnswer(ctx, engine, instance, digest, storageMiB, volumes)
	if err != nil {
		return nil, err
	}
	if !present {
		return container.Absent{
			Reference: reference.String(),
			Reason:    container.AbsentImageLost,
			Detail: "image " + digest.String() + ", which " + reference.String() +
				" is bound to, is no longer whole in the store: " + container.FixFetch(reference.String()),
		}, nil
	}
	if priorRecorded {
		oldCurrent := prior.current.String()
		events := appendGenerationEvent(prior.events, generationEvent{
			Time:      time.Now().UTC(),
			Action:    generationActionSwitch,
			From:      oldCurrent,
			To:        digest.String(),
			Reference: reference.String(),
		})
		err = writeFullGeneration(ctx, engine, instance, generationRecord{
			Reference: reference.String(),
			Current:   digest.String(),
			Previous:  oldCurrent,
			Events:    events,
		})
	} else {
		err = writeGeneration(ctx, engine, instance, reference, digest)
	}
	if err != nil {
		return nil, err
	}
	return ready, nil
}

// unbound answers the absence of an image no binding names: its fetch is
// running or waiting, its last fetch failed, or no fetch of it was asked for.
func (s *Store) unbound(reference registry.Reference) container.Absent {
	if absent, queued := s.fetches.standing(reference); queued {
		return absent
	}
	return container.Absent{Reference: reference.String(), Reason: container.AbsentNeverFetched}
}

// readyAnswer answers the ready answer of instance on digest, after it
// created the writable folder and any declared volume folders and applied
// their project-quota caps when enforced, and false when the image folder of
// digest is absent or holds no completion mark.
func (s *Store) readyAnswer(ctx context.Context, engine container.EngineClient, instance string, digest registry.Digest, storageMiB uint32, volumes []container.VolumeRequest) (container.Ready, bool, error) {
	architecture, err := registry.RunningArchitecture()
	if err != nil {
		return container.Ready{}, false, err
	}
	var ready container.Ready
	present := false
	err = s.withRoot(func(root *storeRoot) error {
		_, markErr := root.readMark(digest)
		if errors.Is(markErr, errNoMark) {
			return nil
		}
		if markErr != nil {
			return markErr
		}
		configured, configErr := root.readImageConfiguration(digest, architecture)
		if configErr != nil {
			return configErr
		}
		writable, folderErr := root.makeWritableFolder(instance, digest)
		if folderErr != nil {
			return folderErr
		}
		var volumeFolders []container.VolumeFolder
		if len(volumes) > 0 {
			volumeFolders = make([]container.VolumeFolder, 0, len(volumes))
			for _, vol := range volumes {
				folder, volErr := root.makeVolumeFolder(instance, vol.Name)
				if volErr != nil {
					return volErr
				}
				volumeFolders = append(volumeFolders, container.VolumeFolder{
					Name:        vol.Name,
					Destination: vol.Destination,
					Folder:      folder,
				})
			}
		}
		ready = configured
		ready.Digest = digest.String()
		ready.ImageFolder = filepath.Join(root.path, imagesFolder, digestFolder(digest), rootfsFolder)
		ready.WritableFolder = writable
		ready.Volumes = volumeFolders
		present = true
		return nil
	})
	if err != nil {
		return container.Ready{}, false, err
	}
	if !present {
		return container.Ready{}, false, nil
	}
	// Apply caps after withRoot closes the store directory descriptor so no FD
	// is held across engine state-store RPCs.
	if err := s.applyFolderCap(ctx, engine, ready.WritableFolder, instance, "", storageMiB); err != nil {
		return container.Ready{}, false, err
	}
	for i, vol := range volumes {
		volSizeMiB := vol.SizeMebibytes
		if volSizeMiB == 0 {
			volSizeMiB = volumeSizeMiBDefault
		}
		if err := s.applyFolderCap(ctx, engine, ready.Volumes[i].Folder, instance, vol.Name, volSizeMiB); err != nil {
			return container.Ready{}, false, err
		}
	}
	return ready, true, nil
}

// makeVolumeFolder creates volumes/<instance>/<volume>/ where absent and
// answers its absolute path. Volumes are keyed without the image digest so
// they survive image updates, rollbacks and layer clears.
func (r *storeRoot) makeVolumeFolder(instance, volume string) (string, error) {
	parent := filepath.Join(volumesFolder, instance)
	vol := filepath.Join(parent, volume)
	if err := r.makeFolder(parent, "the volumes of container "+instance); err != nil {
		return "", err
	}
	if err := r.makeFolder(vol, "the volume "+volume+" of container "+instance); err != nil {
		return "", err
	}
	return filepath.Join(r.path, vol), nil
}

// makeWritableFolder creates layers/<instance>/sha256-<hex>/ where it is
// absent and answers its absolute path. The runtime creates the overlay's
// upper and work folders inside it.
//
// It is created by the resolve, not by the fetch worker: the worker writes
// images, blobs and staging only, and a resolve that waited behind a fetch of
// minutes would hold its container's start for as long.
func (r *storeRoot) makeWritableFolder(instance string, digest registry.Digest) (string, error) {
	parent := filepath.Join(layersFolder, instance)
	layer := filepath.Join(parent, digestFolder(digest))
	if err := r.makeFolder(parent, "the writable layers of container "+instance); err != nil {
		return "", err
	}
	if err := r.makeFolder(layer, "the writable layer of container "+instance+" on "+digest.String()); err != nil {
		return "", err
	}
	return filepath.Join(r.path, layer), nil
}

// makeFolder creates the folder name beneath the store root with the store's
// mode, and refuses a name that holds anything but a folder. purpose says
// what the store keeps there.
func (r *storeRoot) makeFolder(name, purpose string) error {
	err := r.root.Mkdir(name, storeMode)
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return storeCannotOpen(r.path, err)
	}
	info, err := r.root.Lstat(name)
	if err != nil {
		return storeCannotOpen(r.path, err)
	}
	if !info.IsDir() {
		folder := filepath.Join(r.path, name)
		return opererr.New(
			"the container store's "+folder+" is not a folder",
			"the store keeps "+purpose+" there",
			"rm "+folder+" && mkdir -m 0700 "+folder,
		)
	}
	return nil
}

// checkVolume refuses a volume name that cannot name one folder under
// volumes/<instance>/.
func checkVolume(instance, volume string) error {
	if why := folderNameDefect(volume); why != "" {
		return opererr.New(
			"the image store cannot use volume "+volume+" of container "+instance+": the name cannot name its volume folder",
			why,
			"delete container instance "+instance+" volume "+volume,
		)
	}
	return nil
}

// folderNameDefect returns the reason name cannot safely name one folder of the
// store, or empty when valid.
func folderNameDefect(name string) string {
	switch name {
	case "", ".":
		return "it names no folder"
	}
	if filepath.Base(name) != name {
		return "it holds a path separator"
	}
	if strings.Contains(name, "..") {
		return "it holds two dots in a row"
	}
	if strings.ContainsAny(name, pathForbidden) {
		return "it holds a comma, a colon or a backslash, which the overlay mount cannot carry"
	}
	return ""
}

// checkInstance refuses a container name that cannot name one folder of the
// store and one state key. The config's pattern admits none of these, so a
// refusal here is a name that reached the store unchecked.
func checkInstance(instance string) error {
	if why := folderNameDefect(instance); why != "" {
		return instanceRefused(instance, why)
	}
	return nil
}

// instanceRefused is the refusal of a container name the store cannot use.
func instanceRefused(instance, why string) error {
	return opererr.New(
		"the image store cannot resolve container "+instance+": the name cannot name its writable layer",
		why,
		"rename the container instance in the configuration, then commit",
	)
}

// requestReference completes the reference the request names. An empty one
// is a config with no image, never a short name of the hub.
func requestReference(request container.ResolveRequest) (registry.Reference, error) {
	fix := "set container instance " + request.Instance + " image REFERENCE"
	if request.Reference == "" {
		return registry.Reference{}, opererr.New(
			"container "+request.Instance+" was not started: its configuration names no image",
			"the store resolves a container by the image reference its configuration names",
			fix,
		)
	}
	reference, err := registry.ParseReference(request.Reference)
	if err != nil {
		return registry.Reference{}, opererr.Wrap(err,
			"container "+request.Instance+" was not started: its image reference is not one the store can complete",
			"a reference is an optional registry host, a repository in lower case, and a tag or a digest",
			fix,
		)
	}
	return reference, nil
}
