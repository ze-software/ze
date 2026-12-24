// Design: docs/architecture/container/image-store.md -- ext4 project-quota allocation, enforcement and usage reporting
// Related: store.go -- Store.quota, Store.quotaMu and InstanceStoreDetail
// Related: resolve.go -- applyFolderCap on writable layers and volumes
// Related: generations.go -- applyFolderCap after ClearLayer recreates the layer folder
// Related: delete.go -- folderUsage and CapsEnforced in ListVolumes and StoreTotals

package imagestore

import (
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/projquota"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	// projectIDBase is the first ext4 project ID allocated by the image store,
	// leaving low IDs untouched for any manual host quota use.
	projectIDBase uint32 = 1000
	// projectIDCounterBytes is the fixed width of meta/container/project-id
	// (4-byte big-endian uint32).
	projectIDCounterBytes = 4
	// projectIDProbeLimit bounds how many consecutive candidate project IDs
	// allocateProjectID checks for existing usage or limits before refusing.
	projectIDProbeLimit = 10000
	// storageFreePartWarn sets where CheckStorageUsage starts to report a
	// capped folder: when no more than one part in storageFreePartWarn of the
	// cap is free, so at 90% used. The kernel still enforces the whole cap.
	storageFreePartWarn uint64 = 10
)

// quotaOps holds the ext4 project-quota operations used by Store so unit tests
// can inject deterministic fake implementations without a prjquota filesystem.
type quotaOps struct {
	probe         func(path string) projquota.Status
	readProject   func(dir string) (uint32, error)
	assignProject func(dir string, projectID uint32) error
	setLimit      func(path string, projectID uint32, limitBytes uint64) error
	readUsage     func(path string, projectID uint32) (projquota.Usage, error)
}

// realQuotaOps returns quotaOps backed directly by internal/core/projquota.
func realQuotaOps() quotaOps {
	return quotaOps{
		probe:         projquota.Probe,
		readProject:   projquota.ReadProject,
		assignProject: projquota.AssignProject,
		setLimit:      projquota.SetLimit,
		readUsage:     projquota.ReadUsage,
	}
}

func readProjectFailed(folderPath, why string, err error) error {
	return opererr.Wrap(err,
		"the container image store cannot read the project id of "+folderPath,
		why,
		container.FixShowDoctor,
	)
}

func readUsageFailed(folderPath, why string, err error) error {
	return opererr.Wrap(err,
		"the container image store cannot read the quota usage of "+folderPath,
		why,
		container.FixShowDoctor,
	)
}

// allocateProjectID returns the next unused non-zero ext4 project ID from
// meta/container/project-id, skipping any ID that already reports usage or a
// limit on the store filesystem. It persists the incremented counter before
// returning so concurrent resolves or crashes never reuse an allocated ID.
func (s *Store) allocateProjectID(ctx context.Context, engine container.EngineClient) (uint32, error) {
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()

	key := zefs.KeyContainerProjectID.Key()
	raw, found, err := engine.StateGet(ctx, key)
	if err != nil {
		return 0, stateUnreadable(key, err)
	}
	candidate := projectIDBase
	if found {
		if len(raw) != projectIDCounterBytes {
			return 0, stateMalformed(key, errors.New("the project-id counter must be 4 bytes"))
		}
		stored := binary.BigEndian.Uint32(raw)
		if stored == 0 {
			return 0, stateMalformed(key, errors.New("the project-id counter is zero"))
		}
		if stored < projectIDBase {
			return 0, stateMalformed(key, errors.New("the project-id counter is below "+textbuf.StringUint(uint64(projectIDBase))))
		}
		candidate = stored
	}

	for range projectIDProbeLimit {
		usage, readErr := s.quota.readUsage(s.path, candidate)
		if readErr != nil {
			return 0, opererr.Wrap(readErr,
				"the container image store cannot check project id "+textbuf.StringUint(uint64(candidate))+" on "+s.path,
				"the store skips project ids that already hold usage or a limit so container caps never share an id",
				container.FixShowDoctor,
			)
		}
		if usage.UsedBytes > 0 {
			if candidate == math.MaxUint32 {
				return 0, projectIDExhausted(candidate)
			}
			candidate++
			continue
		}
		if usage.LimitBytes > 0 {
			if candidate == math.MaxUint32 {
				return 0, projectIDExhausted(candidate)
			}
			candidate++
			continue
		}
		if candidate == math.MaxUint32 {
			return 0, projectIDExhausted(candidate)
		}
		var encoded [projectIDCounterBytes]byte
		binary.BigEndian.PutUint32(encoded[:], candidate+1)
		if putErr := engine.StatePut(ctx, key, encoded[:]); putErr != nil {
			return 0, opererr.Wrap(putErr,
				"the container image store could not advance "+key,
				"the counter is persisted before assigning a project id so two folders never share one cap",
				container.FixShowDoctor,
			)
		}
		return candidate, nil
	}
	return 0, opererr.New(
		"the container image store found no free project id within "+textbuf.StringUint(projectIDProbeLimit)+" attempts",
		"the store bounds its probe loop so allocation cannot stall while checking existing quota entries",
		container.FixShowDoctor,
	)
}

func projectIDExhausted(candidate uint32) error {
	return opererr.New(
		"the container project id counter is exhausted at "+textbuf.StringUint(uint64(candidate)),
		"the counter cannot advance past uint32 max without wrapping onto reserved project id 0",
		container.FixShowDoctor,
	)
}

// applyFolderCap ensures folderPath carries a non-zero ext4 project ID and has
// hard limit sizeMiB (in mebibytes) applied when the store filesystem enforces
// project quotas. It does nothing when the filesystem is not enforcing quotas.
func (s *Store) applyFolderCap(ctx context.Context, engine container.EngineClient, folderPath, instance, volume string, sizeMiB uint32) error {
	if s.quota.probe(s.path).State != projquota.StateEnforced {
		return nil
	}
	if sizeMiB == 0 {
		return opererr.New(
			"the storage cap for "+folderPath+" is zero mebibytes",
			"a hard project quota limit must be positive so writes remain bounded",
			folderCapFix(instance, volume),
		)
	}
	id, err := s.quota.readProject(folderPath)
	if err != nil {
		return readProjectFailed(folderPath,
			"the store reads each folder's existing project id from the filesystem before applying its storage cap",
			err)
	}
	if id == 0 {
		id, err = s.allocateProjectID(ctx, engine)
		if err != nil {
			return err
		}
		if assignErr := s.quota.assignProject(folderPath, id); assignErr != nil {
			if errors.Is(assignErr, projquota.ErrFolderNotEmpty) {
				return opererr.Wrap(assignErr,
					"the container image store cannot enforce a storage cap on "+folderPath+": the folder is not empty and has no project id",
					"ext4 project inheritance only covers entries created after the id is assigned, so existing data would escape the cap",
					folderCapFix(instance, volume),
				)
			}
			return opererr.Wrap(assignErr,
				"the container image store cannot assign project id "+textbuf.StringUint(uint64(id))+" to "+folderPath,
				"the folder needs a project id before the kernel can enforce its storage cap",
				container.FixShowDoctor,
			)
		}
	}
	limitBytes := uint64(sizeMiB) << 20
	if err := s.quota.setLimit(s.path, id, limitBytes); err != nil {
		return opererr.Wrap(err,
			"the container image store cannot set the storage cap of "+folderPath+" to "+textbuf.StringUint(uint64(sizeMiB))+" MiB",
			"the kernel enforces the configured hard block limit for project id "+textbuf.StringUint(uint64(id)),
			container.FixShowDoctor,
		)
	}
	return nil
}

func folderCapFix(instance, volume string) string {
	if volume == "" {
		return "ze clear container layer name " + instance
	}
	return "delete container instance " + instance + " volume " + volume
}

// folderUsage returns the bytes used by relPath beneath root. When enforced is
// true and the folder carries a non-zero project ID, it reports kernel quota
// accounting from readUsage. Otherwise it falls back to dirSize.
func (s *Store) folderUsage(root *storeRoot, relPath string, enforced bool) (uint64, error) {
	if !enforced {
		return dirSize(root, relPath)
	}
	folderPath := filepath.Join(root.path, relPath)
	id, err := s.quota.readProject(folderPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, readProjectFailed(folderPath,
			"the store reports kernel quota usage when project quota enforcement is active",
			err)
	}
	if id == 0 {
		return dirSize(root, relPath)
	}
	usage, err := s.quota.readUsage(s.path, id)
	if err != nil {
		return 0, readUsageFailed(folderPath,
			"the store reports exact kernel quota usage when project quota enforcement is active",
			err)
	}
	return usage.UsedBytes, nil
}

// storageNearCap reports whether used is at or above 90% of limit. It compares
// the free space with one tenth of limit: that is exact for every pair of
// whole byte counts, since the free space is whole too and rounding the tenth
// down excludes none, and nothing is multiplied, so nothing can overflow.
func storageNearCap(used, limit uint64) bool {
	if used >= limit {
		return true
	}
	return limit-used <= limit/storageFreePartWarn
}

// CheckStorageUsage returns capped writable layers and volumes whose kernel
// quota usage is at or above 90% of their hard limit. It does not wait for the
// limit itself: the kernel releases what a refused write reserved, so a folder
// whose writes are refused can stay just below its cap. One large write to a
// very small cap can still be refused below 90%, and is not reported. When
// project quota enforcement is inactive on the store filesystem it returns
// nil, nil. It only reads and never prepares or modifies store directories.
func (s *Store) CheckStorageUsage() ([]container.StorageUsageFinding, error) {
	if s.pathErr != nil {
		return nil, s.pathErr
	}
	if s.quota.probe(s.path).State != projquota.StateEnforced {
		return nil, nil
	}
	root, err := openStoreRoot(s.path)
	if err != nil {
		return nil, err
	}
	var findings []container.StorageUsageFinding
	inspect := func(relPath, instance, volume string) error {
		folderPath := filepath.Join(root.path, relPath)
		id, readErr := s.quota.readProject(folderPath)
		if readErr != nil {
			if errors.Is(readErr, fs.ErrNotExist) {
				return nil
			}
			return readProjectFailed(folderPath,
				"the doctor check compares each capped folder's kernel quota usage against its hard limit",
				readErr)
		}
		if id == 0 {
			return nil
		}
		usage, usageErr := s.quota.readUsage(s.path, id)
		if usageErr != nil {
			return readUsageFailed(folderPath,
				"the doctor check compares each capped folder's kernel quota usage against its hard limit",
				usageErr)
		}
		if usage.LimitBytes == 0 {
			return nil
		}
		if storageNearCap(usage.UsedBytes, usage.LimitBytes) {
			findings = append(findings, container.StorageUsageFinding{
				Instance:   instance,
				Volume:     volume,
				UsedBytes:  usage.UsedBytes,
				LimitBytes: usage.LimitBytes,
			})
		}
		return nil
	}
	scanErr := scanStorageUsage(root, inspect)
	closeErr := root.close()
	if closeErr != nil {
		return nil, errors.Join(scanErr, storeCannotOpen(s.path, closeErr))
	}
	if scanErr != nil {
		return nil, scanErr
	}
	slices.SortFunc(findings, func(a, b container.StorageUsageFinding) int {
		if c := strings.Compare(a.Instance, b.Instance); c != 0 {
			return c
		}
		return strings.Compare(a.Volume, b.Volume)
	})
	return findings, nil
}

func scanStorageUsage(root *storeRoot, inspect func(relPath, instance, volume string) error) error {
	layerInstances, err := readSubdirNames(root, layersFolder)
	if err != nil {
		return err
	}
	for _, inst := range layerInstances {
		digests, dErr := readSubdirNames(root, filepath.Join(layersFolder, inst))
		if dErr != nil {
			return dErr
		}
		for _, name := range digests {
			if _, parseErr := parseDigestFolder(name); parseErr != nil {
				continue
			}
			if err := inspect(filepath.Join(layersFolder, inst, name), inst, ""); err != nil {
				return err
			}
		}
	}
	volInstances, err := readSubdirNames(root, volumesFolder)
	if err != nil {
		return err
	}
	for _, inst := range volInstances {
		vols, vErr := readSubdirNames(root, filepath.Join(volumesFolder, inst))
		if vErr != nil {
			return vErr
		}
		for _, vol := range vols {
			if err := inspect(filepath.Join(volumesFolder, inst, vol), inst, vol); err != nil {
				return err
			}
		}
	}
	return nil
}
