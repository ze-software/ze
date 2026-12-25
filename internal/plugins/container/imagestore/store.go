// Design: docs/architecture/container/image-store.md -- the store, the seam it fills and the commands it answers
// Related: register.go -- the registration that installs newStore
// Related: layout.go -- the store root every operation opens

package imagestore

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/projquota"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/internal/plugins/container/registry"
)

// The store and the image commands must agree on the seam. Compile-time
// checks, so a drift fails the build rather than refusing every command.
var (
	_ container.Store             = (*Store)(nil)
	_ container.ImageOperations   = (*Store)(nil)
	_ container.StoreChecker      = (*Store)(nil)
	_ container.StoreDetail       = (*Store)(nil)
	_ container.StoreUsageChecker = (*Store)(nil)
)

// storeLog is the store's logger. It reports what no caller is waiting for:
// a store root that could not be prepared when the plugin started.
var storeLog = slogutil.LazyLoggerWithDesc("container.store", "OCI container image and layer storage")

// Store is the image store of one run of the container plugin.
//
// In place: the store root under the data directory, its folders and modes,
// staging emptied at start, the fetch on one worker with its queue, its kept
// blobs and its free-space rule, layer application, publication by one rename
// and the binding of the reference, the image listing with fetches in flight,
// failed fetches and previous generations, resolve with capped writable
// layers and volumes when project quotas are enforced, image update and
// rollback, layer retention and clear, image and volume deletion, volume
// listing, and store totals (with live quota enforcement reporting).
//
// No handle is kept between operations: each opens the store root, checks
// it, and closes it, so a store root that changed mode or owner while Ze ran
// is refused at the next operation. Safe for concurrent use.
type Store struct {
	// notices is what the store tells the runtime: an image present, a
	// restart on a new generation, or a stop-work-restart sequence.
	notices container.StoreNotices
	// engine is the link to the engine's state store, which holds the
	// bindings and the generation records. It is the process's link, set at
	// construction and never changed; a field so the package's tests can hand
	// the store a fake engine.
	engine *engineLink
	// config holds the running snapshot of configured instances and declared
	// volumes. Set at construction to &appliedConfig; a field so tests can
	// isolate their own snapshot.
	config *appliedConfigSnapshot
	// fetches is the queue of the one worker that runs every fetch.
	fetches fetchQueue
	// clientConfig answers how the registry a reference names is reached.
	// space answers the space of the store's filesystem. checkWritable probes
	// whether the store root is writable without mutating it. answerWait bounds
	// how long the fetch command waits for its fetch. largestImage overrides
	// the configured expanded-bytes bound of one image when non-zero. Each is
	// set at construction and never changes; they are fields so the package's
	// tests can point them at a test registry, a filesystem of a chosen size,
	// a simulated read-only root and a shorter wait.
	clientConfig  func(registry.Reference) (registry.Config, error)
	space         func(path string) (diskspace.Blocks, error)
	checkWritable func(dir *os.File, path string) error
	answerWait    time.Duration
	largestImage  uint64
	// path is the absolute path of the store root. pathErr replaces it when
	// no data directory resolved. Both are set at construction, exactly one
	// of them, and never change.
	path    string
	pathErr error
	// mu guards prepared, which is true once a preparation of this run
	// succeeded. Staging is emptied by that preparation and never again in
	// the run: emptying it later would remove the work of a fetch in flight.
	mu       sync.Mutex
	prepared bool
	// quota holds the ext4 project-quota callbacks; quotaMu serializes
	// allocation against meta/container/project-id within one process.
	quota   quotaOps
	quotaMu sync.Mutex
	// heldMu guards held, the digest each container holds from its Hold to
	// its release, by container name.
	heldMu sync.Mutex
	held   map[string]string
}

// newStore builds the store for one run of the plugin over the data
// directory Ze resolves. It starts no worker: the plugin calls it from its
// engine entry, never from a declaration query.
func newStore(notices container.StoreNotices) container.Store {
	return openStore(paths.DefaultDataDir(), notices)
}

// openStore builds the store over dataDir and prepares its root: the
// folders are created where they are absent and staging is emptied, once in
// this run. A root that cannot be prepared now is not fatal to the plugin:
// every operation tries again and answers the refusal it meets.
func openStore(dataDir string, notices container.StoreNotices) *Store {
	s := &Store{
		notices:       notices,
		engine:        &receivedEngine,
		config:        &appliedConfig,
		clientConfig:  engineClientConfig,
		space:         diskspace.Stat,
		checkWritable: checkStoreWritable,
		quota:         realQuotaOps(),
		answerWait:    fetchAnswerWaitDefault,
		largestImage:  0,
	}
	s.path, s.pathErr = storePath(dataDir)
	if err := s.withRoot(func(*storeRoot) error { return nil }); err != nil {
		storeLog().Warn("container: the image store could not be prepared at start",
			"error", err, "code", container.CodeStoreUnwritable)
	}
	return s
}

// RegistryConfigured reports whether the running configuration holds a usable
// container registry entry for host. Implements container.RegistryChecker.
// Safe for concurrent use.
func (s *Store) RegistryConfigured(host string) bool {
	entry, ok := appliedRegistries.current().entry(host)
	if !ok {
		return false
	}
	return usableSource(entry.sourceAddress)
}

// storePath answers the absolute path of the store root under dataDir. An
// empty dataDir is no data directory: the binary sits in no known layout and
// the override is not set, so the store has no place and says so.
func storePath(dataDir string) (string, error) {
	if dataDir == "" {
		return "", opererr.New(
			"the container store has no data directory",
			"ze derives it from the location of its binary, which matches no known layout, and ze.data.dir is not set",
			"export ZE_DATA_DIR=/var/lib/ze, then start ze again",
		)
	}
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return "", opererr.Wrap(err,
			"the container store's data directory "+dataDir+" cannot be made absolute",
			"the store hands the runtime absolute folders",
			"export ZE_DATA_DIR=/var/lib/ze, then start ze again",
		)
	}
	return filepath.Join(absolute, storeFolder), nil
}

// withRoot opens the store root, hands it to use, and closes it. The first
// open of the run that succeeds also prepares the root.
func (s *Store) withRoot(use func(*storeRoot) error) error {
	root, err := s.openRoot()
	if err != nil {
		return err
	}
	useErr := use(root)
	closeErr := root.close()
	if closeErr == nil {
		return useErr
	}
	return errors.Join(useErr, closeErr)
}

// openRoot opens the store root, preparing it when no preparation of this
// run succeeded yet. The caller MUST close the answer.
func (s *Store) openRoot() (*storeRoot, error) {
	if s.pathErr != nil {
		return nil, s.pathErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prepared {
		return openStoreRoot(s.path)
	}
	root, err := prepareStoreRoot(s.path)
	if err != nil {
		return nil, err
	}
	s.prepared = true
	return root, nil
}

// largestImageLimit answers the expanded-bytes bound for one image: the test
// override when non-zero, otherwise the running config's store largest-image
// value (defaulting to 1024 MiB).
func (s *Store) largestImageLimit() uint64 {
	if s.largestImage != 0 {
		return s.largestImage
	}
	return s.config.largestImageBytes()
}

// CheckStore answers whether the store root can be used now, for the doctor
// check container-store: the refusal the next operation would meet, or nil.
// It opens and checks the root and changes nothing: unlike an operation, it
// never prepares the root, because doctor only reads.
func (s *Store) CheckStore() error {
	if s.pathErr != nil {
		return s.pathErr
	}
	root, err := openStoreRoot(s.path)
	if err != nil {
		return err
	}
	if err := s.checkWritable(root.dir, s.path); err != nil {
		if closeErr := root.close(); closeErr != nil {
			return errors.Join(err, storeCannotOpen(s.path, closeErr))
		}
		return err
	}
	if err := root.close(); err != nil {
		return storeCannotOpen(s.path, err)
	}
	return nil
}

// CheckStoreSpace answers whether the store's filesystem holds the reserve a
// fetch leaves, for the doctor check container-store: nil when it does, the
// free bytes, the reserve and the command that frees space when it does not,
// and a refusal when the space cannot be read. It reads the space through
// readSpace, the reading checkSpace refuses a fetch on, so the doctor and a
// fetch never disagree about the reserve. It changes nothing.
func (s *Store) CheckStoreSpace() error {
	if s.pathErr != nil {
		return s.pathErr
	}
	space, err := s.readSpace(s.path)
	if err != nil {
		return opererr.Wrap(err,
			"the free space of the container store "+s.path+" cannot be read",
			"a fetch that does not know the space it takes could fill the filesystem the configuration lives on, so a fetch of an image the store does not hold is refused",
			container.FixShowKernelLog,
		)
	}
	if space.free < space.reserve {
		return opererr.New(
			"the filesystem of the container store "+s.path+" has "+textbuf.StringUint(space.free)+
				" bytes free, below its reserve of "+textbuf.StringUint(space.reserve)+" bytes",
			"a fetch of an image the store does not hold is refused, so the filesystem the configuration lives on stays writable",
			container.FixDeleteAllImages,
		)
	}
	return nil
}

// Hold records that instance holds the image of resolved, for the listing's
// used-by column and delete/clear/volume protection, until the release it
// answers is called.
func (s *Store) Hold(instance string, resolved container.Ready) func() {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	if s.held == nil {
		s.held = map[string]string{}
	}
	s.held[instance] = resolved.Digest
	var once sync.Once
	return func() {
		once.Do(func() {
			s.heldMu.Lock()
			defer s.heldMu.Unlock()
			// A later hold of the same container on another digest is not
			// this hold's to release.
			if s.held[instance] == resolved.Digest {
				delete(s.held, instance)
			}
		})
	}
}

// isInstanceHeld reports whether instance holds any active runtime Hold.
func (s *Store) isInstanceHeld(instance string) bool {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	_, held := s.held[instance]
	return held
}

// isLayerHeld reports whether instance actively holds digest.
func (s *Store) isLayerHeld(instance, digest string) bool {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	return s.held[instance] == digest
}

// holders answers the containers that hold digest, sorted.
func (s *Store) holders(digest string) []string {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	names := []string{}
	for instance, held := range s.held {
		if held == digest {
			names = append(names, instance)
		}
	}
	slices.Sort(names)
	return names
}

// heldCopy returns a snapshot of the active Hold map.
func (s *Store) heldCopy() map[string]string {
	s.heldMu.Lock()
	defer s.heldMu.Unlock()
	out := make(map[string]string, len(s.held))
	maps.Copy(out, s.held)
	return out
}

// ListImages answers one row for each published image (present or previous),
// then one for each fetch in flight, fetching with the bytes it received, and
// one for the last failed fetch of each reference, failed with its sentence
// and its code.
func (s *Store) ListImages(ctx context.Context) ([]container.ImageRow, error) {
	// The queue is read before the folders. A fetch publishes its image and
	// only then ends, so a fetch read as in flight is either not published
	// yet or published by the time the folders are read, and its row is
	// dropped then: the image shows once, never twice and never not at all.
	queued := s.fetches.rows()
	configured := s.config.configuredInstances()
	currentDigests := map[string]struct{}{}
	previousDigests := map[string]struct{}{}
	genHolders := map[string][]string{}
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
			currentDigests[cur] = struct{}{}
			genHolders[cur] = append(genHolders[cur], inst.name)
			if gen.hasPrevious {
				prev := gen.previous.String()
				previousDigests[prev] = struct{}{}
				genHolders[prev] = append(genHolders[prev], inst.name)
			}
		}
	}
	var rows []container.ImageRow
	err := s.withRoot(func(root *storeRoot) error {
		var listErr error
		rows, listErr = root.images()
		return listErr
	})
	if err != nil {
		return nil, err
	}
	published := make(map[string]struct{}, len(rows))
	for i := range rows {
		digest := rows[i].Digest
		published[digest] = struct{}{}
		active := s.holders(digest)
		rows[i].UsedBy = mergeHolders(active, genHolders[digest])
		if len(active) > 0 {
			continue
		}
		if _, isCurrent := currentDigests[digest]; isCurrent {
			continue
		}
		if _, isPrevious := previousDigests[digest]; isPrevious {
			rows[i].State = container.ImageStatePrevious
		}
	}
	for i := range queued {
		if _, ok := published[queued[i].resolved]; ok {
			continue
		}
		rows = append(rows, queued[i].row)
	}
	return rows, nil
}

// InstanceStoreDetail returns the previous digest, writable-layer disk usage,
// and volume rows for instance. Missing layer or volume directories report 0
// and an empty slice rather than an error.
func (s *Store) InstanceStoreDetail(ctx context.Context, instance string) (container.StoreInstanceDetail, error) {
	detail := container.StoreInstanceDetail{
		Volumes: []container.VolumeRow{},
	}
	if s.pathErr != nil {
		return detail, s.pathErr
	}
	engine, err := s.engine.engine()
	if err != nil {
		return detail, err
	}
	gen, recorded, err := readGeneration(ctx, engine, instance)
	if err != nil {
		return detail, err
	}
	if recorded && gen.hasPrevious {
		detail.PreviousDigest = gen.previous.String()
	}
	configured := map[string]configuredVolume{}
	if inst, ok := s.config.configuredInstanceByName(instance); ok {
		maps.Copy(configured, inst.volumes)
	}
	err = s.withRoot(func(root *storeRoot) error {
		enforced := s.quota.probe(s.path).State == projquota.StateEnforced
		digestNames, dErr := readSubdirNames(root, filepath.Join(layersFolder, instance))
		if dErr != nil {
			return dErr
		}
		for _, name := range digestNames {
			used, sizeErr := s.folderUsage(root, filepath.Join(layersFolder, instance, name), enforced)
			if sizeErr != nil {
				return sizeErr
			}
			detail.StorageUsed += used
		}
		volNames, vErr := readSubdirNames(root, filepath.Join(volumesFolder, instance))
		if vErr != nil {
			return vErr
		}
		for _, vol := range volNames {
			used, sizeErr := s.folderUsage(root, filepath.Join(volumesFolder, instance, vol), enforced)
			if sizeErr != nil {
				return sizeErr
			}
			if cfg, declared := configured[vol]; declared {
				detail.Volumes = append(detail.Volumes, container.VolumeRow{
					Instance: instance,
					Name:     vol,
					Size:     uint64(cfg.sizeMebibytes) << 20,
					Used:     used,
					State:    container.VolumeStateInUse,
				})
				delete(configured, vol)
				continue
			}
			detail.Volumes = append(detail.Volumes, container.VolumeRow{
				Instance: instance,
				Name:     vol,
				Size:     0,
				Used:     used,
				State:    container.VolumeStateOrphan,
			})
		}
		return nil
	})
	if err != nil {
		return container.StoreInstanceDetail{}, err
	}
	for name, cfg := range configured {
		detail.Volumes = append(detail.Volumes, container.VolumeRow{
			Instance: instance,
			Name:     name,
			Size:     uint64(cfg.sizeMebibytes) << 20,
			Used:     0,
			State:    container.VolumeStateInUse,
		})
	}
	slices.SortFunc(detail.Volumes, func(a, b container.VolumeRow) int {
		return strings.Compare(a.Name, b.Name)
	})
	return detail, nil
}

// mergeHolders merges active runtime holders and generation holders into a
// sorted, deduplicated non-nil slice.
func mergeHolders(active, fromGen []string) []string {
	if len(active) == 0 && len(fromGen) == 0 {
		return []string{}
	}
	merged := make([]string, 0, len(active)+len(fromGen))
	merged = append(merged, active...)
	merged = append(merged, fromGen...)
	slices.Sort(merged)
	return slices.Compact(merged)
}
