// Design: docs/architecture/container/image-store.md -- deletion, volumes and store totals
// Related: store.go -- Hold, holders, ListImages
// Related: state.go -- readGeneration
// Related: config_snapshot.go -- configuredInstances, isVolumeDeclared

package imagestore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/projquota"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/plugins/container/registry"
)

// Staging prefixes for removals.
const (
	stagedImageDeletePrefix  = "image-delete-"
	stagedBlobDeletePrefix   = "blob-delete-"
	stagedVolumeDeletePrefix = "volume-delete-"
	stagedTokenBytes         = 8
)

// moveToStagingAndRemove moves relPath beneath root into staging/<prefix><rand>
// and removes it. It answers false, nil when relPath does not exist.
func moveToStagingAndRemove(root *storeRoot, relPath, prefix string) (bool, error) {
	if _, err := root.root.Lstat(relPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, storeCannotOpen(root.path, err)
	}
	var token [stagedTokenBytes]byte
	if _, err := rand.Read(token[:]); err != nil {
		return false, storeCannotOpen(root.path, err)
	}
	staged := prefix + hex.EncodeToString(token[:])
	stagedPath := filepath.Join(stagingFolder, staged)
	if err := root.root.Rename(relPath, stagedPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, storeCannotOpen(root.path, err)
	}
	if err := root.removeStaged(staged); err != nil {
		return true, err
	}
	return true, nil
}

// dirSize sums the sizes of regular files beneath relPath without following
// symlinks or using recursion. It returns 0, nil when relPath does not exist.
func dirSize(root *storeRoot, relPath string) (uint64, error) {
	info, err := root.root.Lstat(relPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, storeCannotOpen(root.path, err)
	}
	if info.Mode().IsRegular() {
		return uint64(info.Size()), nil //nolint:gosec // G115: a regular file size is never negative
	}
	if !info.IsDir() {
		return 0, nil
	}
	var total uint64
	stack := []string{relPath}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		folder, openErr := root.root.Open(cur)
		if openErr != nil {
			if errors.Is(openErr, fs.ErrNotExist) {
				continue
			}
			return 0, storeCannotOpen(root.path, openErr)
		}
		entries, readErr := folder.ReadDir(-1)
		closeErr := folder.Close()
		if readErr != nil {
			return 0, storeCannotOpen(root.path, readErr)
		}
		if closeErr != nil {
			return 0, storeCannotOpen(root.path, closeErr)
		}
		for _, entry := range entries {
			child := filepath.Join(cur, entry.Name())
			mode := entry.Type()
			if mode == fs.ModeSymlink {
				continue
			}
			if mode.IsDir() {
				stack = append(stack, child)
				continue
			}
			if !mode.IsRegular() {
				continue
			}
			entryInfo, infoErr := entry.Info()
			if infoErr != nil {
				if errors.Is(infoErr, fs.ErrNotExist) {
					continue
				}
				return 0, storeCannotOpen(root.path, infoErr)
			}
			if entryInfo.Size() > 0 {
				total += uint64(entryInfo.Size()) //nolint:gosec // G115: checked positive above
			}
		}
	}
	return total, nil
}

// protectedImages builds a map from digest string to the reason it must be
// kept, combining active runtime Holds and every configured container's
// current and previous generations. It fails closed if any generation record
// cannot be read.
func (s *Store) protectedImages(ctx context.Context, configured []configuredInstance) (map[string]string, error) {
	protected := map[string]string{}
	if len(configured) > 0 {
		engine, err := s.engine.engine()
		if err != nil {
			return nil, err
		}
		for _, inst := range configured {
			gen, recorded, err := readGeneration(ctx, engine, inst.name)
			if err != nil {
				return nil, err
			}
			if !recorded {
				continue
			}
			cur := gen.current.String()
			protected[cur] = "container " + inst.name + " (current)"
			if gen.hasPrevious {
				prev := gen.previous.String()
				if _, already := protected[prev]; !already {
					protected[prev] = "container " + inst.name + " (previous)"
				}
			}
		}
	}
	for inst, digest := range s.heldCopy() {
		if _, already := protected[digest]; !already {
			protected[digest] = "container " + inst + " (held)"
		}
	}
	return protected, nil
}

// DeleteImage removes the single image named by digestText unless a configured
// container holds it as its current or previous generation, or actively holds
// it while running.
func (s *Store) DeleteImage(ctx context.Context, digestText string) (container.DeleteAnswer, error) {
	digest, err := registry.ParseDigest(digestText)
	if err != nil {
		return container.DeleteAnswer{}, opererr.Wrap(err,
			"delete container image was not run: the digest is not valid",
			"an image is deleted by its sha256 digest",
			"ze delete container image digest DIGEST",
		)
	}
	configured := s.config.configuredInstances()
	protected, err := s.protectedImages(ctx, configured)
	if err != nil {
		return container.DeleteAnswer{}, err
	}
	if reason, kept := protected[digest.String()]; kept {
		return container.DeleteAnswer{}, opererr.New(
			"image "+digest.String()+" cannot be deleted: it is held by "+reason,
			"an image a configured container holds as its current or previous generation, or actively holds while running, is kept so the container can run or roll back to it",
			container.FixShowImageList,
		)
	}
	var size uint64
	var boundRef string
	err = s.withRoot(func(root *storeRoot) error {
		rel := filepath.Join(imagesFolder, digestFolder(digest))
		mark, markErr := root.readMark(digest)
		switch {
		case markErr == nil:
			size = mark.ExpandedBytes
			boundRef = mark.Reference
		case errors.Is(markErr, errNoMark):
			if _, statErr := root.root.Lstat(rel); errors.Is(statErr, fs.ErrNotExist) {
				return imageNotFound(digest.String())
			}
			var sizeErr error
			size, sizeErr = dirSize(root, rel)
			if sizeErr != nil {
				return sizeErr
			}
		default:
			var sizeErr error
			size, sizeErr = dirSize(root, rel)
			if sizeErr != nil {
				return sizeErr
			}
		}
		removed, removeErr := moveToStagingAndRemove(root, rel, stagedImageDeletePrefix)
		if removeErr != nil {
			return removeErr
		}
		if !removed {
			return imageNotFound(digest.String())
		}
		return nil
	})
	if err != nil {
		return container.DeleteAnswer{}, err
	}
	if boundRef != "" {
		s.clearDeletedImageIssue(ctx, boundRef)
	}
	return container.DeleteAnswer{
		Deleted: []container.DeletedImage{{Digest: digest.String(), Size: size}},
		Kept:    []container.KeptImage{},
	}, nil
}

// DeleteAllImages removes every image no configured container holds and empties
// blobs/ when no fetch is active. It fails closed if any generation record
// cannot be read.
func (s *Store) DeleteAllImages(ctx context.Context) (container.DeleteAnswer, error) {
	configured := s.config.configuredInstances()
	protected, err := s.protectedImages(ctx, configured)
	if err != nil {
		return container.DeleteAnswer{}, err
	}
	answer := container.DeleteAnswer{
		Deleted: []container.DeletedImage{},
		Kept:    []container.KeptImage{},
	}
	var deletedRefs []string
	err = s.withRoot(func(root *storeRoot) error {
		rows, listErr := root.images()
		if listErr != nil {
			return listErr
		}
		for _, row := range rows {
			if reason, kept := protected[row.Digest]; kept {
				answer.Kept = append(answer.Kept, container.KeptImage{
					Digest: row.Digest,
					Reason: reason,
				})
				continue
			}
			digest, parseErr := registry.ParseDigest(row.Digest)
			if parseErr != nil {
				return parseErr
			}
			rel := filepath.Join(imagesFolder, digestFolder(digest))
			removed, removeErr := moveToStagingAndRemove(root, rel, stagedImageDeletePrefix)
			if removeErr != nil {
				return removeErr
			}
			if removed {
				answer.Deleted = append(answer.Deleted, container.DeletedImage{
					Digest: row.Digest,
					Size:   row.Size,
				})
				if row.Reference != "" {
					deletedRefs = append(deletedRefs, row.Reference)
				}
			}
		}
		if s.fetches.idle() {
			if blobErr := emptyBlobsViaStaging(root); blobErr != nil {
				return blobErr
			}
		}
		return nil
	})
	if err != nil {
		return container.DeleteAnswer{}, err
	}
	for _, ref := range deletedRefs {
		s.clearDeletedImageIssue(ctx, ref)
	}
	return answer, nil
}

// clearDeletedImageIssue drops any failed fetch row for reference and clears
// its active report-bus issue when the failure carried a fetch event code.
func (s *Store) clearDeletedImageIssue(ctx context.Context, reference string) {
	prevCode := s.fetches.forgetFailureForRef(reference)
	if !isFetchEventCode(prevCode) {
		return
	}
	engine, err := s.engine.engine()
	if err != nil {
		return
	}
	if clearErr := engine.ClearIssue(ctx, prevCode, reference); clearErr != nil {
		storeLog().Warn("container: failed to clear deleted image fetch issue on report bus",
			"code", diagnostic.CodeDoctorInternalDefect, "issue", prevCode, "reference", reference, "error", clearErr)
	}
}

// emptyBlobsViaStaging removes every entry under blobs/ by renaming it into
// staging and removing it.
func emptyBlobsViaStaging(root *storeRoot) error {
	folder, err := root.root.Open(blobsFolder)
	if err != nil {
		return storeCannotOpen(root.path, err)
	}
	names, readErr := folder.Readdirnames(-1)
	closeErr := folder.Close()
	if readErr != nil {
		return storeCannotOpen(root.path, readErr)
	}
	if closeErr != nil {
		return storeCannotOpen(root.path, closeErr)
	}
	for _, name := range names {
		if _, err := moveToStagingAndRemove(root, filepath.Join(blobsFolder, name), stagedBlobDeletePrefix); err != nil {
			return err
		}
	}
	return nil
}

type volumeKey struct {
	instance string
	name     string
}

// ListVolumes merges configured volumes (in-use) and on-disk volumes not
// declared in the configuration (orphan), sorted by instance then name.
func (s *Store) ListVolumes(context.Context) ([]container.VolumeRow, error) {
	configured := map[volumeKey]configuredVolume{}
	for _, inst := range s.config.configuredInstances() {
		for name, vol := range inst.volumes {
			configured[volumeKey{instance: inst.name, name: name}] = vol
		}
	}
	rows := []container.VolumeRow{}
	err := s.withRoot(func(root *storeRoot) error {
		enforced := s.quota.probe(s.path).State == projquota.StateEnforced
		instNames, readErr := readSubdirNames(root, volumesFolder)
		if readErr != nil {
			return readErr
		}
		for _, inst := range instNames {
			volNames, volErr := readSubdirNames(root, filepath.Join(volumesFolder, inst))
			if volErr != nil {
				return volErr
			}
			for _, vol := range volNames {
				used, sizeErr := s.folderUsage(root, filepath.Join(volumesFolder, inst, vol), enforced)
				if sizeErr != nil {
					return sizeErr
				}
				key := volumeKey{instance: inst, name: vol}
				if cfg, declared := configured[key]; declared {
					rows = append(rows, container.VolumeRow{
						Instance: inst,
						Name:     vol,
						Size:     uint64(cfg.sizeMebibytes) << 20,
						Used:     used,
						State:    container.VolumeStateInUse,
					})
					delete(configured, key)
					continue
				}
				rows = append(rows, container.VolumeRow{
					Instance: inst,
					Name:     vol,
					Size:     0,
					Used:     used,
					State:    container.VolumeStateOrphan,
				})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for key, cfg := range configured {
		rows = append(rows, container.VolumeRow{
			Instance: key.instance,
			Name:     key.name,
			Size:     uint64(cfg.sizeMebibytes) << 20,
			Used:     0,
			State:    container.VolumeStateInUse,
		})
	}
	slices.SortFunc(rows, func(a, b container.VolumeRow) int {
		if c := strings.Compare(a.Instance, b.Instance); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return rows, nil
}

// DeleteVolume removes volumes/<instance>/<volume> via staging when the config
// no longer declares it and instance is not held. It removes volumes/<instance>
// afterwards when empty.
func (s *Store) DeleteVolume(_ context.Context, instance, volume string) (container.VolumeDeleteAnswer, error) {
	if err := checkInstance(instance); err != nil {
		return container.VolumeDeleteAnswer{}, err
	}
	if err := checkVolume(instance, volume); err != nil {
		return container.VolumeDeleteAnswer{}, err
	}
	if s.config.isVolumeDeclared(instance, volume) {
		return container.VolumeDeleteAnswer{}, opererr.New(
			"volume "+volume+" of container "+instance+" cannot be deleted: the configuration still declares it",
			"only a volume removed from the configuration can be deleted, so stored data is never removed under a configured container",
			"delete container instance "+instance+" volume "+volume,
		)
	}
	if s.isInstanceHeld(instance) {
		return container.VolumeDeleteAnswer{}, opererr.New(
			"volume "+volume+" of container "+instance+" cannot be deleted: container "+instance+" is running",
			"a running container holds its volumes until cleanup finishes",
			"ze show container list",
		)
	}
	var size uint64
	err := s.withRoot(func(root *storeRoot) error {
		rel := filepath.Join(volumesFolder, instance, volume)
		if _, statErr := root.root.Lstat(rel); statErr != nil {
			if errors.Is(statErr, fs.ErrNotExist) {
				return volumeNotFound(instance, volume)
			}
			return storeCannotOpen(root.path, statErr)
		}
		var sizeErr error
		size, sizeErr = dirSize(root, rel)
		if sizeErr != nil {
			return sizeErr
		}
		removed, removeErr := moveToStagingAndRemove(root, rel, stagedVolumeDeletePrefix)
		if removeErr != nil {
			return removeErr
		}
		if !removed {
			return volumeNotFound(instance, volume)
		}
		parent := filepath.Join(volumesFolder, instance)
		if rmErr := root.root.Remove(parent); rmErr != nil {
			if errors.Is(rmErr, fs.ErrNotExist) {
				return nil
			}
			if errors.Is(rmErr, syscall.ENOTEMPTY) {
				return nil
			}
			if errors.Is(rmErr, syscall.EEXIST) {
				return nil
			}
			return storeCannotOpen(root.path, rmErr)
		}
		return nil
	})
	if err != nil {
		return container.VolumeDeleteAnswer{}, err
	}
	return container.VolumeDeleteAnswer{
		Instance: instance,
		Name:     volume,
		Size:     size,
	}, nil
}

// StoreTotals answers the store path, filesystem total/free/reserve bytes,
// CapsEnforced from the live project-quota probe, and the per-instance
// writable layers found on disk.
func (s *Store) StoreTotals(context.Context) (container.StoreTotals, error) {
	if s.pathErr != nil {
		return container.StoreTotals{}, s.pathErr
	}
	storageByInstance := map[string]uint32{}
	for _, inst := range s.config.configuredInstances() {
		storageByInstance[inst.name] = inst.storageMebibytes
	}
	var (
		space    storeSpace
		enforced bool
	)
	layers := []container.LayerRow{}
	err := s.withRoot(func(root *storeRoot) error {
		enforced = s.quota.probe(s.path).State == projquota.StateEnforced
		var spaceErr error
		space, spaceErr = s.readSpace(s.path)
		if spaceErr != nil {
			return opererr.Wrap(spaceErr,
				"the free space of the container store "+s.path+" cannot be read",
				"the store reports exact filesystem totals or refuses rather than guess",
				container.FixShowKernelLog,
			)
		}
		instNames, readErr := readSubdirNames(root, layersFolder)
		if readErr != nil {
			return readErr
		}
		for _, inst := range instNames {
			digestNames, dErr := readSubdirNames(root, filepath.Join(layersFolder, inst))
			if dErr != nil {
				return dErr
			}
			var capBytes uint64
			if storageMiB, ok := storageByInstance[inst]; ok {
				capBytes = uint64(storageMiB) << 20
			}
			for _, name := range digestNames {
				digest, parseErr := parseDigestFolder(name)
				if parseErr != nil {
					continue
				}
				used, sizeErr := s.folderUsage(root, filepath.Join(layersFolder, inst, name), enforced)
				if sizeErr != nil {
					return sizeErr
				}
				layers = append(layers, container.LayerRow{
					Instance: inst,
					Digest:   digest.String(),
					Size:     capBytes,
					Used:     used,
				})
			}
		}
		return nil
	})
	if err != nil {
		return container.StoreTotals{}, err
	}
	slices.SortFunc(layers, func(a, b container.LayerRow) int {
		if c := strings.Compare(a.Instance, b.Instance); c != 0 {
			return c
		}
		return strings.Compare(a.Digest, b.Digest)
	})
	return container.StoreTotals{
		Path:         s.path,
		Total:        space.total,
		Free:         space.free,
		Reserve:      space.reserve,
		CapsEnforced: enforced,
		Layers:       layers,
	}, nil
}

// readSubdirNames returns the names of directory entries directly inside relPath.
func readSubdirNames(root *storeRoot, relPath string) ([]string, error) {
	folder, err := root.root.Open(relPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, storeCannotOpen(root.path, err)
	}
	entries, readErr := folder.ReadDir(-1)
	closeErr := folder.Close()
	if readErr != nil {
		return nil, storeCannotOpen(root.path, readErr)
	}
	if closeErr != nil {
		return nil, storeCannotOpen(root.path, closeErr)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func imageNotFound(digest string) error {
	return opererr.New(
		"image "+digest+" is not in the store",
		"the store can delete only an image it holds",
		container.FixShowImageList,
	)
}

func volumeNotFound(instance, volume string) error {
	return opererr.New(
		"volume "+volume+" of container "+instance+" is not in the store",
		"the store can delete only a volume folder that exists",
		"ze show container volume list",
	)
}
