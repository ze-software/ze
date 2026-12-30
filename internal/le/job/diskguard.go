// Design: docs/contributing/running-commands.md -- disk-floor admission guard without import cycles

package job

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/filelock"
)

const (
	// DefaultDiskSoftGiB is the free-space floor below which admission triggers
	// safe cache relief in the background/before starting heavy work.
	DefaultDiskSoftGiB = 30
	// DefaultDiskHardGiB is the hard free-space floor below which admission
	// refuses new heavy jobs until space is reclaimed.
	DefaultDiskHardGiB = 20

	diskReliefSoftInterval = 300 * time.Second
	diskReliefHardInterval = 120 * time.Second
	diskReliefLockWait     = 10 * time.Second
	diskReliefLockName     = ".disk-relief.lock"
	diskReliefStampName    = ".disk-relief.ts"
)

// DiskSoftGiBKey and DiskHardGiBKey configure the soft and hard free-disk floors
// enforced before admitting a heavy job. Setting either to 0 disables that floor.
const (
	DiskSoftGiBKey = "ze.job.disk.soft.gib"
	DiskHardGiBKey = "ze.job.disk.hard.gib"
)

var (
	diskSoftEntry = env.MustRegister(env.EnvEntry{
		Key:         DiskSoftGiBKey,
		Type:        typeInt,
		Default:     "30",
		Description: "free disk GiB soft floor triggering debounced cache relief before heavy jobs",
		Private:     true,
	})
	diskHardEntry = env.MustRegister(env.EnvEntry{
		Key:         DiskHardGiBKey,
		Type:        typeInt,
		Default:     "20",
		Description: "free disk GiB hard floor below which heavy job admission refuses to start",
		Private:     true,
	})
)

// DiskReliefFunc relieves caches under root to keep at least belowBytes free.
type DiskReliefFunc func(root string, belowBytes int64) error

var (
	diskReliefMu sync.RWMutex
	diskReliefFn DiskReliefFunc
)

// RegisterDiskRelief installs the cache-relief callback used by job admission.
// internal/le/scratch registers it at init so job does not import scratch.
func RegisterDiskRelief(fn DiskReliefFunc) {
	diskReliefMu.Lock()
	defer diskReliefMu.Unlock()
	diskReliefFn = fn
}

func currentDiskRelief() DiskReliefFunc {
	diskReliefMu.RLock()
	defer diskReliefMu.RUnlock()
	return diskReliefFn
}

func diskBytesFromGiB(gib int) uint64 {
	if gib <= 0 {
		return 0
	}
	return uint64(gib) * diskspace.BytesPerGiB
}

func (a *Admission) diskFreeBytes(path string) (uint64, error) {
	if a.freeDisk != nil {
		return a.freeDisk(path)
	}
	return diskspace.Free(path)
}

func (a *Admission) diskProbePath() string {
	dir := a.jobsDir()
	if _, err := os.Lstat(dir); err == nil {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return resolved
		}
	}
	return a.Root
}

// checkDiskBeforeAdmit checks the volume hosting the registry/checkout against
// DiskSoftBytes and DiskHardBytes, running debounced cache relief if needed
// and refusing admission when free space remains below DiskHardBytes.
func (a *Admission) checkDiskBeforeAdmit() error {
	if a.DiskSoftBytes == 0 && a.DiskHardBytes == 0 {
		return nil
	}
	probe := a.diskProbePath()
	free, err := a.diskFreeBytes(probe)
	if err != nil {
		return opererr.Wrap(err,
			"cannot measure free disk space before starting heavy job",
			"heavy builds on a full disk produce false failures and corrupt tool caches",
			"check disk space with `df -h` and `./le job report`")
	}

	if a.DiskSoftBytes > 0 && free < a.DiskSoftBytes {
		interval := diskReliefSoftInterval
		if a.DiskHardBytes > 0 && free < a.DiskHardBytes {
			interval = diskReliefHardInterval
		}
		a.maybeRelieveDisk(interval)
		if updated, err := a.diskFreeBytes(probe); err == nil {
			free = updated
		}
	}

	if a.DiskHardBytes > 0 && free < a.DiskHardBytes {
		var problem textbuf.Buffer
		problem.Str("free disk space is ").Str(diskspace.GiB(free)).
			Str(" (below the ").Str(diskspace.GiB(a.DiskHardBytes)).Str(" floor)")
		return opererr.New(
			problem.String(),
			"starting heavy builds below the disk floor risks full-disk failures and cache corruption",
			"./le scratch relieve below 30G")
	}
	return nil
}

func (a *Admission) maybeRelieveDisk(interval time.Duration) {
	fn := a.diskRelief
	if fn == nil {
		fn = currentDiskRelief()
	}
	if fn == nil {
		return
	}
	dir := a.jobsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // shared job registry directory
		return
	}
	lockPath := filepath.Join(dir, diskReliefLockName)
	lock, err := filelock.Open(lockPath, time.Now().Add(diskReliefLockWait), nil)
	if err != nil {
		return
	}
	defer func() { _ = lock.Close() }()

	now := time.Now()
	stampPath := filepath.Join(dir, diskReliefStampName)
	if last, ok := readReliefStamp(stampPath); ok && now.Sub(last) < interval {
		return
	}
	writeReliefStamp(stampPath, now)

	target := int64(a.DiskSoftBytes) //nolint:gosec // GiB floor fits in int64
	if target <= 0 {
		target = DefaultDiskSoftGiB * diskspace.BytesPerGiB
	}
	if err := fn(a.Root, target); err != nil {
		var tb textbuf.Buffer
		a.note(tb.Str("[disk-guard] cache relief reported: ").Err(err).String())
	}
}

func readReliefStamp(path string) (time.Time, bool) {
	raw, err := os.ReadFile(path) //nolint:gosec // internal timestamp file inside registry
	if err != nil {
		return time.Time{}, false
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(sec, 0), true
}

func writeReliefStamp(path string, now time.Time) {
	tmp := path + ".tmp." + formatInt64(int64(os.Getpid()))
	if err := os.WriteFile(tmp, []byte(formatInt64(now.Unix())+"\n"), 0o644); err != nil { //nolint:gosec // internal debounce timestamp
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			_ = os.Remove(tmp)
		}
	}
}
