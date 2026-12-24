// Design: docs/architecture/container/image-store.md -- ext4 project-quota allocation, enforcement and usage reporting
// Related: store.go -- Store.quota, Store.quotaMu and InstanceStoreDetail
// Related: resolve.go -- applyFolderCap on writable layers and volumes
// Related: generations.go -- applyFolderCap after ClearLayer recreates the layer folder
// Related: state.go -- readGeneration, which names the current layer
// Related: delete.go -- folderUsage and CapsEnforced in ListVolumes and StoreTotals

package imagestore

import (
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"math"
	"math/bits"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
	// storageUsageStateTimeout bounds the generation records one
	// CheckStorageUsage reads from the engine, all of them together.
	storageUsageStateTimeout = 10 * time.Second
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

// nearCapLayer is one writable layer at or above 90% of its cap: its folder
// name, which names the image generation it belongs to, and its finding, still
// without a remedy.
type nearCapLayer struct {
	folder  string
	finding container.StorageUsageFinding
}

// CheckStorageUsage returns the volumes and the writable layers whose kernel
// quota usage is at or above 90% of their hard limit. It does not wait for the
// limit itself: the kernel releases what a refused write reserved, so a folder
// whose writes are refused can stay just below its cap. One large write to a
// very small cap can still be refused below 90%, and is not reported.
// layerFindings decides which writable layers are reported and the remedy each
// one carries. When project quota enforcement is inactive on the store
// filesystem it returns nil, nil. It only reads and never prepares or modifies
// store directories.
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
	var (
		findings []container.StorageUsageFinding
		layers   []nearCapLayer
	)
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
		if !storageNearCap(usage.UsedBytes, usage.LimitBytes) {
			return nil
		}
		finding := container.StorageUsageFinding{
			Instance:   instance,
			Volume:     volume,
			UsedBytes:  usage.UsedBytes,
			LimitBytes: usage.LimitBytes,
		}
		if volume == "" {
			layers = append(layers, nearCapLayer{folder: filepath.Base(relPath), finding: finding})
			return nil
		}
		findings = append(findings, finding)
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
	// The root is closed first, so no store folder is held open across the
	// reads of the engine's state.
	reported, err := s.layerFindings(layers)
	if err != nil {
		return nil, err
	}
	findings = append(findings, reported...)
	slices.SortFunc(findings, func(a, b container.StorageUsageFinding) int {
		if c := strings.Compare(a.Instance, b.Instance); c != 0 {
			return c
		}
		return strings.Compare(a.Volume, b.Volume)
	})
	return findings, nil
}

// layerFindings answers the findings of layers, at most one per instance, each
// with its remedy.
//
// Of a configured instance only the current generation's layer counts: nothing
// writes the retained previous one, and neither a larger cap nor the clear
// command reaches it. An instance the configuration does not hold is reported
// for its fullest layer, because the clear command removes all of them.
//
// A layer below 90% of its configured cap has a kernel limit older than that
// cap. A held instance is starting, running or stopping, and the remedy is a
// restart. One that is not held writes nothing, and its next start applies the
// cap, so it is not reported.
func (s *Store) layerFindings(layers []nearCapLayer) ([]container.StorageUsageFinding, error) {
	ctx, cancel := context.WithTimeout(context.Background(), storageUsageStateTimeout)
	defer cancel()
	var findings []container.StorageUsageFinding
	// orphans holds the index in findings of each instance that is not
	// configured.
	orphans := map[string]int{}
	for i := range layers {
		finding := layers[i].finding
		cfg, configured := s.config.configuredInstanceByName(finding.Instance)
		if !configured {
			finding.NoLargerCap = container.NoLargerCapNotConfigured
			index, seen := orphans[finding.Instance]
			if !seen {
				orphans[finding.Instance] = len(findings)
				findings = append(findings, finding)
				continue
			}
			if layerFuller(&finding, &findings[index]) {
				findings[index] = finding
			}
			continue
		}
		current, err := s.isCurrentLayer(ctx, finding.Instance, layers[i].folder)
		if err != nil {
			return nil, err
		}
		if !current {
			continue
		}
		configuredMiB := cfg.storageMebibytes
		if configuredMiB == 0 {
			configuredMiB = storageSizeMiBDefault
		}
		if storageNearCap(finding.UsedBytes, uint64(configuredMiB)<<20) {
			finding.LargerCapMiB, finding.NoLargerCap = s.largerLayerCap(&finding, configuredMiB)
			findings = append(findings, finding)
			continue
		}
		if !s.isInstanceHeld(finding.Instance) {
			continue
		}
		finding.PendingCapMiB = configuredMiB
		findings = append(findings, finding)
	}
	return findings, nil
}

// layerFuller reports whether a uses a larger part of its limit than b, or
// more bytes when the parts are equal. It compares the cross products in 128
// bits, so no usage and no limit can overflow.
func layerFuller(a, b *container.StorageUsageFinding) bool {
	aHigh, aLow := bits.Mul64(a.UsedBytes, b.LimitBytes)
	bHigh, bLow := bits.Mul64(b.UsedBytes, a.LimitBytes)
	if aHigh != bHigh {
		return aHigh > bHigh
	}
	if aLow != bLow {
		return aLow > bLow
	}
	return a.UsedBytes > b.UsedBytes
}

// isCurrentLayer reports whether folder is the writable layer of the current
// generation of instance.
//
// An instance with no generation record has no current layer. ClearLayer
// clears nothing for it, so the clear command must not be proposed, and its
// next start records a generation before anything writes to a layer.
func (s *Store) isCurrentLayer(ctx context.Context, instance, folder string) (bool, error) {
	engine, err := s.engine.engine()
	if err != nil {
		return false, err
	}
	gen, recorded, err := readGeneration(ctx, engine, instance)
	if err != nil {
		return false, err
	}
	// refuse-by-default: guards layerFindings -- with no generation record no layer is current, and the clear command would clear nothing
	if !recorded {
		return false, nil
	}
	return folder == digestFolder(gen.current), nil
}

// largerLayerCap answers the storage value in MiB that takes the writable
// layer of finding below 90% of its cap, or 0 and the reason there is none.
// The usage MUST be at or above 90% of configuredMiB, the configured storage.
// It proposes twice that value, doubled again while the usage would still be
// near it: a cap lowered under the data can need more than one doubling. Two
// bounds apply: the configuration's maximum, and the larger of the usage and
// the kernel's limit plus the free space above the store's reserve.
//
// Every answer is above configuredMiB: a usage that is near the configured cap
// is near every smaller one too, and a cap it is near is never answered.
func (s *Store) largerLayerCap(finding *container.StorageUsageFinding, configuredMiB uint32) (uint32, container.NoLargerCap) {
	used := finding.UsedBytes
	maxMiB := uint64(container.StorageSizeMiBMax)
	largerMiB := min(uint64(configuredMiB)*2, maxMiB)
	for largerMiB < maxMiB && storageNearCap(used, largerMiB<<20) {
		largerMiB = min(largerMiB*2, maxMiB)
	}
	if storageNearCap(used, largerMiB<<20) {
		return 0, container.NoLargerCapMaximum
	}
	space, err := s.readSpace(s.path)
	if err != nil {
		// A failed reading must not lead to the command that deletes data, and
		// a cap larger than the disk does no harm.
		storeLog().Warn("container: the free space of the image store could not be read, so the proposed storage cap ignores it",
			"instance", finding.Instance, "path", s.path, "error", err, "code", container.CodeStoreFull)
		return uint32(largerMiB), container.NoLargerCapUnspecified
	}
	spareMiB := (max(space.free, space.reserve) - space.reserve) >> 20
	// The layer can grow by the spare space from what it already uses, which
	// is above the kernel's limit when the cap was lowered under the data.
	largerMiB = min(largerMiB, max(used, finding.LimitBytes)>>20+spareMiB)
	if storageNearCap(used, largerMiB<<20) {
		return 0, container.NoLargerCapNoSpace
	}
	return uint32(largerMiB), container.NoLargerCapUnspecified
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
