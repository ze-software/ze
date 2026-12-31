// Design: docs/contributing/running-commands.md -- "When the disk is full", identical named builds share their content
// Overview: livetrim.go -- trimLiveness, which runs this step after the removals
// Related: storetrim.go -- the trim's directory, locks and report
// Related: clone_darwin.go, clone_linux.go, clone_other.go -- the platform's clone call

package scratch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

const (
	// shareTimeout bounds one sharing step. What it leaves is the next trim's.
	shareTimeout = 5 * time.Minute
	// hashChunkBytes is how much is hashed between two looks at the deadline.
	hashChunkBytes = 1 << 20

	launcherBinary = "le"
	// noBinDirectory is what a row says in a checkout that has built nothing.
	noBinDirectory = "no bin/ directory"
	// launcherStagingPrefix starts the name the `le` script builds a named
	// build under, bin/le-<name>/le.new.<pid>, before it renames it to le. The
	// script takes no lock for a named build, so this file is its one mark.
	launcherStagingPrefix = "le.new."
	// shareStaging is where a clone waits beside the build it replaces. One
	// name is enough because shareLockName admits one trim at a time, and it
	// lets the next trim remove what a killed one left.
	shareStaging = "le.share"

	// The lock and the record of this step, under storeTrimDir.
	shareLockName   = "share.lock"
	shareRecordName = "shared-builds.json"
)

// errBuildChanged says a build was published, rewritten or is being built while
// the step looked at it. The build is left alone and the next trim judges it.
var errBuildChanged = errors.New("the build changed while the trim looked at it")

// buildIdentity tells whether a path still holds the file that was looked at.
type buildIdentity struct {
	Inode      uint64 `json:"inode"`
	Size       int64  `json:"size"`
	ModifiedNS int64  `json:"modified-ns"`
}

// buildRecord is one line of the record: the content a file had when it was
// hashed.
//
// Two recorded builds with one digest already share a clone, because a build is
// recorded only as the first of its content or after it was replaced by a clone
// of a recorded one. So a build whose identity matches its record is not read.
//
// The record only ever spares work. No build is replaced on its word: the build
// and the clone are both hashed in the run that replaces it, so a stale line can
// lose a chance to share and can never put wrong bytes in a build.
type buildRecord struct {
	buildIdentity
	SHA256 string `json:"sha256"`
}

// launcherBuild is one bin/le-<name>/le as the step found it.
type launcherBuild struct {
	entry    string // le-<name>, the record's key
	path     string
	mode     fs.FileMode
	modified time.Time
	identity buildIdentity
}

// buildOperations are the two operations on build content a test replaces.
type buildOperations struct {
	clone func(source, target string) error
	hash  func(ctx context.Context, path string) (string, error)
}

// sharePass is one sharing step in progress.
type sharePass struct {
	buildOperations
	row     *StoreTrim
	records map[string]buildRecord // by launcherBuild.entry
	// cloneProven is set once this filesystem cloned a file, so one that
	// cannot costs one refused call rather than the hash of every build.
	cloneProven bool
}

// shareLaunchers replaces each bin/le-<name>/le whose content another one holds
// by a copy-on-write clone of it, so identical builds take the space of one.
// They stay separate files: a session that rewrites its build changes no other,
// which a hard link would not give. It deletes no build, and where the
// filesystem cannot clone it changes nothing and the row says so.
func shareLaunchers(ctx context.Context, root string, row *StoreTrim, operations buildOperations) {
	builds, err := launcherBuilds(row.Path)
	if errors.Is(err, fs.ErrNotExist) {
		row.Skipped = noBinDirectory
		return
	}
	if err != nil {
		row.Error = err.Error()
		return
	}
	bySize := map[int64][]launcherBuild{}
	candidates := false
	for _, build := range builds {
		size := build.identity.Size
		row.SizeBefore += size
		bySize[size] = append(bySize[size], build)
		if len(bySize[size]) > 1 {
			candidates = true
		}
	}
	row.SizeAfter = row.SizeBefore
	row.Kept = len(builds)
	if !candidates {
		return
	}

	directory := filepath.Join(root, storeTrimDir)
	if err := os.MkdirAll(directory, 0o750); err != nil {
		row.Error = err.Error()
		return
	}
	lock, err := os.OpenFile(filepath.Join(directory, shareLockName), os.O_RDONLY|os.O_CREATE, 0o600) //nolint:gosec // a fixed name under the resolved checkout's tmp/store-trim
	if err != nil {
		row.Error = err.Error()
		return
	}
	defer lock.Close() //nolint:errcheck // closing releases the lock
	held, err := tryLock(lock)
	if err != nil {
		row.Error = err.Error()
		return
	}
	if !held {
		row.Skipped = "another trim is sharing the builds now"
		return
	}

	recordPath := filepath.Join(directory, shareRecordName)
	pass := &sharePass{buildOperations: operations, row: row, records: readShareRecord(recordPath, builds)}
	limited, cancel := context.WithTimeout(ctx, shareTimeout)
	defer cancel()
	pass.share(limited, bySize)
	// Written after an unfinished step too, so the next one continues it.
	if err := writeShareRecord(recordPath, pass.records); err != nil {
		row.Error = err.Error()
	}
}

// launcherBuilds answers every named build under bin, in name order. A link or
// a file under the name is not the script's, and is left out.
func launcherBuilds(bin string) ([]launcherBuild, error) {
	entries, err := os.ReadDir(bin)
	if err != nil {
		return nil, err
	}
	var builds []launcherBuild
	for _, entry := range entries {
		if _, ok := gotoolchain.NamedLauncherName(entry.Name()); !ok {
			continue
		}
		if !entry.IsDir() {
			continue
		}
		build, err := statBuild(filepath.Join(bin, entry.Name(), launcherBinary))
		if errors.Is(err, errBuildChanged) {
			continue
		}
		if err != nil {
			return nil, err
		}
		builds = append(builds, build)
	}
	return builds, nil
}

// statBuild answers the build at path, and errBuildChanged when no regular file
// is there.
func statBuild(path string) (launcherBuild, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return launcherBuild{}, errBuildChanged
	}
	if err != nil {
		return launcherBuild{}, err
	}
	if !info.Mode().IsRegular() {
		return launcherBuild{}, errBuildChanged
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return launcherBuild{}, errors.New(path + ": the filesystem reports no inode")
	}
	return launcherBuild{
		entry: filepath.Base(filepath.Dir(path)), path: path, mode: info.Mode(), modified: info.ModTime(),
		identity: buildIdentity{Inode: stat.Ino, Size: info.Size(), ModifiedNS: info.ModTime().UnixNano()},
	}, nil
}

// share judges each group of builds of one size, the largest first so a step
// that runs out of time has freed the most. Only builds of one size can be
// identical, so a size that occurs once is never read.
func (p *sharePass) share(ctx context.Context, bySize map[int64][]launcherBuild) {
	sizes := make([]int64, 0, len(bySize))
	for size := range bySize {
		sizes = append(sizes, size)
	}
	slices.Sort(sizes)
	for _, size := range slices.Backward(sizes) {
		if len(bySize[size]) < 2 {
			continue
		}
		if !p.shareGroup(ctx, bySize[size]) {
			return
		}
	}
}

// shareGroup shares the builds of one size, and answers false when the whole
// step must stop: the filesystem cannot clone, or the time is up.
func (p *sharePass) shareGroup(ctx context.Context, group []launcherBuild) bool {
	keepers := map[string]launcherBuild{} // by digest
	var unread []launcherBuild
	for _, build := range group {
		record, recorded := p.records[build.entry]
		if !recorded {
			unread = append(unread, build)
			continue
		}
		keepers[record.SHA256] = build
	}
	for _, build := range unread {
		err := p.shareBuild(ctx, keepers, build)
		switch {
		case err == nil:
		case cannotClone(err):
			p.row.Skipped = "the filesystem cannot clone a file, so identical builds stay separate copies: " + err.Error()
			return false
		case ctx.Err() != nil:
			p.row.Unfinished = "the time limit was reached; the next trim continues"
			return false
		case errors.Is(err, errBuildChanged), errors.Is(err, fs.ErrNotExist):
			p.row.Contended = build.path
		default:
			p.row.Error = err.Error()
		}
	}
	return true
}

// shareBuild hashes one build the record does not cover. The first build of its
// content becomes the keeper, and any other is replaced by a clone of the
// keeper.
func (p *sharePass) shareBuild(ctx context.Context, keepers map[string]launcherBuild, build launcherBuild) error {
	if err := notBeingBuilt(build); err != nil {
		return err
	}
	if !p.cloneProven {
		err := besideBuild(build, func(staged string) error { return p.clone(build.path, staged) })
		if err != nil {
			return err
		}
		p.cloneProven = true
	}
	digest, err := p.hash(ctx, build.path)
	if err != nil {
		return err
	}
	keeper, found := keepers[digest]
	if !found {
		if err := unchanged(build); err != nil {
			return err
		}
		keepers[digest] = build
		p.records[build.entry] = buildRecord{buildIdentity: build.identity, SHA256: digest}
		return nil
	}
	shared, err := p.replace(ctx, keeper, build, digest)
	if err != nil {
		return err
	}
	p.records[build.entry] = buildRecord{buildIdentity: shared, SHA256: digest}
	p.row.Shared++
	p.row.SharedBytes += build.identity.Size
	p.row.Kept--
	return nil
}

// replace puts a clone of keeper in place of build, whose content hashed to
// digest, and answers the identity of the file now there. The rename is atomic,
// so a caller executes the old file or the clone, and a process already running
// keeps its inode.
//
// The order of the last three steps matters. The script writes le.new.<pid>,
// runs several commands, then renames it. So a build published between the
// first look and the rename shows either that file or a changed identity.
func (p *sharePass) replace(ctx context.Context, keeper, build launcherBuild, digest string) (buildIdentity, error) {
	var shared launcherBuild
	err := besideBuild(build, func(staged string) error {
		if err := p.clone(keeper.path, staged); err != nil {
			return err
		}
		if err := os.Chmod(staged, build.mode); err != nil {
			return err
		}
		if err := os.Chtimes(staged, time.Time{}, build.modified); err != nil {
			return err
		}
		clonedDigest, err := p.hash(ctx, staged)
		if err != nil {
			return err
		}
		if clonedDigest != digest {
			return errBuildChanged // the keeper was rewritten since it was hashed
		}
		if shared, err = statBuild(staged); err != nil {
			return err
		}
		if err := notBeingBuilt(build); err != nil {
			return err
		}
		if err := unchanged(build); err != nil {
			return err
		}
		return os.Rename(staged, build.path)
	})
	return shared.identity, err
}

// besideBuild runs work with the staging path in the build's directory, then
// removes whatever work left there and puts the directory's modification time
// back. trimLaunchers reads that time to tell an unused build from a used one,
// so without this a step that ran every hour would keep every build for ever. A
// launcher that writes there meanwhile is still seen, by its own file's time.
func besideBuild(build launcherBuild, work func(staged string) error) error {
	directory := filepath.Dir(build.path)
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	staged := filepath.Join(directory, shareStaging)
	// A trim killed before its rename leaves its clone, and the lock says no
	// living trim owns it.
	if err := removeIfPresent(staged); err != nil {
		return err
	}
	workErr := work(staged)
	removeErr := removeIfPresent(staged)
	timeErr := os.Chtimes(directory, time.Time{}, info.ModTime())
	return errors.Join(workErr, removeErr, timeErr)
}

// removeIfPresent removes a file, and accepts that it is already gone.
func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// notBeingBuilt answers errBuildChanged while the script's staging file stands
// beside the build.
func notBeingBuilt(build launcherBuild) error {
	entries, err := os.ReadDir(filepath.Dir(build.path))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), launcherStagingPrefix) {
			return errBuildChanged
		}
	}
	return nil
}

// unchanged answers errBuildChanged when the path no longer holds the file the
// step first saw there.
func unchanged(build launcherBuild) error {
	now, err := statBuild(build.path)
	if err != nil {
		return err
	}
	if now.identity != build.identity {
		return errBuildChanged
	}
	return nil
}

// cannotClone answers whether a clone failed because of where the files are, so
// that no other build here can be cloned either: the filesystem or the platform
// has no clone call, or the two files are on different filesystems.
func cannotClone(err error) bool {
	if errors.Is(err, errors.ErrUnsupported) {
		return true
	}
	if errors.Is(err, syscall.ENOTTY) {
		return true
	}
	return errors.Is(err, syscall.EXDEV)
}

// hashFile answers the SHA-256 of a file in hexadecimal, and stops at the
// context's deadline.
func hashFile(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // a named build under the checkout's bin/, or its clone
	if err != nil {
		return "", err
	}
	defer file.Close() //nolint:errcheck // opened for reading only
	digest := sha256.New()
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		_, err := io.CopyN(digest, file, hashChunkBytes)
		if errors.Is(err, io.EOF) {
			return hex.EncodeToString(digest.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

// readShareRecord answers the recorded lines that still describe a build. A
// record that is missing or cannot be read answers none, which is safe: every
// build is then hashed again, and the write that follows replaces the record or
// reports why it cannot.
func readShareRecord(path string, builds []launcherBuild) map[string]buildRecord {
	current := map[string]buildRecord{}
	data, err := os.ReadFile(path) //nolint:gosec // a fixed name under the resolved checkout's tmp/store-trim
	if err != nil {
		return current
	}
	var recorded map[string]buildRecord
	if err := json.Unmarshal(data, &recorded); err != nil {
		return current
	}
	for _, build := range builds {
		record, found := recorded[build.entry]
		if !found {
			continue
		}
		if record.buildIdentity == build.identity {
			current[build.entry] = record
		}
	}
	return current
}

// writeShareRecord replaces the record.
func writeShareRecord(path string, records map[string]buildRecord) error {
	data, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return replaceFile(path, data)
}
