// Design: docs/architecture/storage-backends.md -- ownership and atomic publication.
package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/zefs"
)

// treeName is the published live tree inside a storage folder, and blobName the
// legacy framed blob beside it that the live opener refuses. lockName is the
// tree's owner lock, initStagePrefix the private stage Create builds before it
// publishes, and replacedInfix the stamp separator moveAside and the importer
// put between a retired name and its timestamp. All are folder entries, never
// paths: every caller joins them onto the folder it holds.
const (
	treeName        = "database"
	blobName        = "database.zefs"
	lockName        = "database.lock"
	initStagePrefix = "database.init-tmp-"
	replacedInfix   = ".replaced-"
)

// TreeName and BlobName are the live tree's and the canonical seed's folder
// entries, for a caller outside the package that must recognize them.
const (
	TreeName = treeName
	BlobName = blobName
)

// Open opens a live tree for its sole writer. The caller MUST Close the handle.
// Blob detection is stat-only and always refuses, including a both-present state.
func Open(dir string) (Storage, error) { return openLive(storeFolder{path: dir, shown: dir}, false) }

// OpenReadOnly allows inspection beside a live owner and refuses every mutation.
// The caller MUST Close the handle.
//
// dir is the folder every file is opened in, and shown is the same folder as
// the caller spelled it, the only one a refusal of the open names. They
// differ for a daemon handler answering a remote caller: it opens the store
// beside the path it resolved, and names it beside the path the caller typed,
// so the caller reads the refusal the local command prints. A caller holding
// one spelling passes it twice.
func OpenReadOnly(dir, shown string) (Storage, error) {
	return openLive(storeFolder{path: dir, shown: shown}, true)
}

// storeFolder is a store folder under its two names: path, which every file
// access uses, and shown, which every refusal of the open names.
type storeFolder struct {
	path  string
	shown string
}

// entry is the path a file access uses for the folder entry name.
func (f storeFolder) entry(name string) string { return filepath.Join(f.path, name) }

// named is the folder entry name as a refusal shows it.
func (f storeFolder) named(name string) string { return filepath.Join(f.shown, name) }

// statRefusal answers a failed lstat of the folder entry name, other than
// its absence, naming the entry as shown: the os error names the path the
// lstat used, so only its cause is kept.
func (f storeFolder) statRefusal(name string, err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	}
	return fmt.Errorf("cannot check %s: %w; give the user ze runs search access to %s", f.named(name), err, f.shown)
}

// open opens the folder for the open path. A refusal names the component
// the walk could not open in the caller's words. The folder itself is named
// as shown on every route. A folder on the path to it keeps zefs's own words
// when the caller spelled the folder as the walk did, and is otherwise named
// only as being on the path to the shown folder: zefs names it by the
// absolute path it built, which a caller on another route never typed.
func (f storeFolder) open() (*os.File, error) {
	folder, err := openFolder(f.path)
	if err == nil {
		return folder, nil
	}
	refusal, ok := errors.AsType[*zefs.ComponentError](err)
	if !ok {
		// The walk's start (the working directory, the root) and the close
		// of a folder it already holds fail without a component. A close
		// error names that folder by the absolute path the walk built.
		if f.shown == f.path {
			return nil, err
		}
		return nil, f.walkRefusal(err)
	}
	if refusal.Component == filepath.Clean(refusal.Folder) {
		return nil, fmt.Errorf("%w: store folder %s cannot be opened: %w; give the user ze runs as read and search access to it, with no symbolic link on its path", ErrPermissions, f.shown, refusal.Err)
	}
	if f.shown == f.path {
		return nil, err
	}
	return nil, fmt.Errorf("%w: store folder %s cannot be opened: a folder on the path to it cannot be opened: %w; give the user ze runs search access to every folder on that path, with no symbolic link on it", ErrPermissions, f.shown, refusal.Err)
}

// walkRefusal names a walk failure that holds no component by the shown
// folder and the bare causes, for a caller on another route: the path errors
// in err name folders by the absolute path the walk built.
func (f storeFolder) walkRefusal(err error) error {
	cause := pathFree(err)
	if errors.Is(err, ErrPermissions) {
		return fmt.Errorf("%w: store folder %s cannot be opened: %w; give the user ze runs search access to ze's working directory and to every folder on the path to the store folder", ErrPermissions, f.shown, cause)
	}
	return fmt.Errorf("store folder %s cannot be opened: %w; check that ze's working directory exists and the file system holding the store folder answers reads", f.shown, cause)
}

// pathFree answers err with each fs.PathError it holds replaced by its bare
// cause and ErrPermissions left out, which the refusal names itself. A node
// that wraps one error keeps its own words. The recursion is bounded by the
// depth of err's wrap tree, which openFolder builds two levels deep.
func pathFree(err error) error {
	switch node := err.(type) { //nolint:errorlint // rewrites each node of the tree, so it matches the node itself, not its chain
	case *fs.PathError:
		return node.Err
	case interface{ Unwrap() []error }:
		var causes []error
		for _, cause := range node.Unwrap() {
			if cause == ErrPermissions { //nolint:errorlint // drops the sentinel node itself, not an error that wraps it
				continue
			}
			causes = append(causes, pathFree(cause))
		}
		return errors.Join(causes...)
	}
	return err
}

// OpenTree opens the exact offline tree path. The canonical database name uses
// the live opener and ownership lock. Caller MUST Close the result.
func OpenTree(path string, writable bool) (Storage, error) {
	dir, name, err := splitStorePath(strings.TrimRight(path, "/"))
	if err != nil {
		return nil, err
	}
	if name == treeName {
		if writable {
			return Open(dir)
		}
		return OpenReadOnly(dir, dir)
	}
	folder, err := openFolder(dir)
	if err != nil {
		return nil, err
	}
	var owner *os.File
	if writable {
		owner, err = lockOwner(folder, name+".lock")
		if err != nil {
			return nil, errors.Join(err, folder.Close())
		}
		// An offline tree sweeps only the frames named for itself. A legacy
		// frame carries no lock name, so only the live owner sweeps it.
		sweepStages(folder, func(entry string) bool { return stagedFor(entry, name) }, slogutil.Logger("storage"))
	}
	result, err := openTree(folder, name, name, owner, !writable)
	if err != nil {
		if owner != nil {
			err = errors.Join(err, owner.Close())
		}
		return nil, errors.Join(err, folder.Close())
	}
	return result, nil
}

func splitStorePath(path string) (string, string, error) {
	dir, name := filepath.Split(path)
	if name == "" {
		return "", "", fmt.Errorf("missing store name: %s", path)
	}
	if name == "." {
		return "", "", fmt.Errorf("invalid store name: %s", path)
	}
	if name == ".." {
		return "", "", fmt.Errorf("invalid store name: %s", path)
	}
	if dir == "" {
		dir = "."
	}
	return dir, name, nil
}

// detect answers whether the folder holds a live tree an ordinary opener may
// use. An import intent is checked first, even beside an existing tree or
// canonical seed: an unfinished import or restore reports ErrImportPending
// naming its recovery command, and nothing is moved here. Every refusal names
// the folder as shown.
func detect(at storeFolder) error {
	if err := pendingImport(at); err != nil {
		return err
	}
	if _, err := os.Lstat(at.entry(blobName)); err == nil {
		blob := at.named(blobName)
		return fmt.Errorf("blob artifact %s is not a live store; run ze init --from %s", blob, blob)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return at.statRefusal(blobName, err)
	}
	if _, err := os.Lstat(at.entry(treeName)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s; run ze init", ErrNoStore, at.named(treeName))
		}
		return at.statRefusal(treeName, err)
	}
	return nil
}

func openLive(at storeFolder, readonly bool) (Storage, error) {
	if err := detect(at); err != nil {
		return nil, err
	}
	folder, err := at.open()
	if err != nil {
		return nil, err
	}
	// Validation precedes the lock so a refused open creates no lock file.
	result, err := openTree(folder, treeName, treeName, nil, readonly)
	if err != nil {
		return nil, errors.Join(err, folder.Close())
	}
	if readonly {
		return result, nil
	}
	owner, err := lockOwner(folder, lockName)
	if err != nil {
		return nil, errors.Join(err, result.Close())
	}
	// The intent check is repeated under the owner lock, so an import that
	// started between detect and the lock is never handed a writer.
	if err := pendingImport(at); err != nil {
		return nil, errors.Join(err, owner.Close(), result.Close())
	}
	// Another owner could have replaced database after the pre-lock validation.
	// Only return the writer if that validated directory still has the live name.
	if err := result.tree.matchLiveTree(); err != nil {
		return nil, errors.Join(err, owner.Close(), result.Close())
	}
	// Only the owner sweeps, and only once it holds the lock: a reader open
	// beside a live owner would otherwise remove that owner's in-flight frames.
	sweepStages(folder, liveLeftover, slogutil.Logger("storage"))
	result.owner = owner
	return result, nil
}

func (t *treeEncoding) matchLiveTree() error {
	named, err := openNode(t.folder, treeName, true)
	if err != nil {
		return err
	}
	same, statErr := sameNode(named, t.root)
	if err := errors.Join(statErr, named.Close()); err != nil {
		return err
	}
	if !same {
		return fmt.Errorf("%w: the live database changed while opening %s; reopen the store", ErrBusy, t.folder.Name())
	}
	return nil
}

// requireLiveTreeOwner excludes both offline siblings, which hold another
// tree's lock, and unpublished initialization stages, which hold no lock.
func (s *store) requireLiveTreeOwner() error {
	if s.owner == nil {
		return fmt.Errorf("the operation requires the live database lock: %w", errors.ErrUnsupported)
	}
	if s.tree.lock != treeName {
		return fmt.Errorf("the offline tree %s does not own the live database lock: %w", s.tree.root.Name(), errors.ErrUnsupported)
	}
	return s.tree.matchLiveTree()
}

// openTree opens tree name in folder. lock is the tree whose owner lock covers
// its writes, which names the frames they stage (stageName): name itself for a
// tree with its own lock, treeName for a stage built under the live lock.
// liveLeftover matches the frames the live owner sweeps: those named for the
// live tree, and the legacy form no write produces any more.
func liveLeftover(entry string) bool {
	return stagedFor(entry, treeName) || stagedLegacy(entry)
}

func openTree(folder *os.File, name, lock string, owner *os.File, readonly bool) (*store, error) {
	root, err := openNode(folder, name, true)
	if err != nil {
		return nil, err
	}
	tree := &treeEncoding{root: root, folder: folder, lock: lock}
	if _, err := tree.list(""); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return newStore(tree, nil, owner, readonly), nil
}

func lockOwner(folder *os.File, name string) (*os.File, error) {
	return lockStoreFile(folder, name, unix.LOCK_EX)
}

// lockStoreFile opens or creates the lock file name in folder and takes mode
// on it without blocking. The stable inode coordinates live owners; its name
// need not survive a host crash, which also releases every flock.
func lockStoreFile(folder *os.File, name string, mode int) (*os.File, error) {
	fd, _, err := openLockNode(folder, name)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", filepath.Join(folder.Name(), name), err)
	}
	file := os.NewFile(uintptr(fd), filepath.Join(folder.Name(), name))
	if err := secureNode(file, false); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if err := unix.Flock(fd, mode|unix.LOCK_NB); err != nil {
		return nil, errors.Join(fmt.Errorf("%w: %s; close its owner before maintenance: %w", ErrBusy, folder.Name(), err), file.Close())
	}
	return file, nil
}

// openLockNode creates the lock beside the store, or opens the one a racing
// process created first.
//
// The exclusive create is what tells the two apart, and it is not an
// optimisation: darwin does not make open(O_CREAT) atomic against a concurrent
// create of the same name, and reports ENOENT to the loser for a file that
// exists (measured 2026-09-19: two threads racing one openat on APFS failed the
// loser 200 times in 200 rounds, with and without O_NOFOLLOW; a plain O_EXCL
// create in the same race reported EEXIST every time). A daemon start that
// coincided with another was therefore refused for a missing lock file instead
// of being told the store has an owner. ownershipLock reads the lock the same
// way, so the package has one shape for a create-or-open.
//
// created reports whether this call's exclusive create made the lock inode.
func openLockNode(folder *os.File, name string) (fd int, created bool, err error) {
	flags := unix.O_RDWR | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	fd, err = unix.Openat(int(folder.Fd()), name, flags|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err == nil {
		return fd, true, nil
	}
	if !errors.Is(err, unix.EEXIST) {
		return fd, false, err
	}
	fd, err = unix.Openat(int(folder.Fd()), name, flags, 0)
	return fd, false, err
}

// Create auto-creates an empty tree, or reopens the completed winner. A busy
// winner still owns its lock and is refused. The caller MUST Close the result.
func Create(dir string) (Storage, error) {
	if err := detect(storeFolder{path: dir, shown: dir}); err == nil {
		return Open(dir)
	} else if !errors.Is(err, ErrNoStore) {
		return nil, err
	}
	result, err := CreatePopulated(dir, func(Storage) error { return nil })
	if errors.Is(err, fs.ErrExist) {
		return Open(dir)
	}
	return result, err
}

// CreatePopulated seeds a private tree and publishes it only after success.
// It strictly refuses an existing tree or blob. The caller MUST Close the result.
func CreatePopulated(dir string, populate func(Storage) error) (Storage, error) {
	return populateTree(dir, populate, false)
}

// ReplacePopulated seeds privately, then replaces under the lifetime owner lock.
// It preserves the old tree/blob as .replaced-<stamp>. Caller MUST Close the result.
func ReplacePopulated(dir string, populate func(Storage) error) (Storage, error) {
	return populateTree(dir, populate, true)
}

func ensureFolder(dir string) (*os.File, error) {
	return openFolderMode(dir, true)
}

func populateTree(dir string, populate func(Storage) error, replace bool) (Storage, error) {
	folder, err := ensureFolder(dir)
	if err != nil {
		return nil, err
	}
	owner, err := lockOwner(folder, lockName)
	if err != nil {
		return nil, errors.Join(err, folder.Close())
	}
	result, err := populateOwned(folder, owner, populate, replace)
	if err != nil {
		return nil, errors.Join(err, owner.Close(), folder.Close())
	}
	return result, nil
}

func populateOwned(folder, owner *os.File, populate func(Storage) error, replace bool) (_ *store, retErr error) {
	if !replace {
		// An unfinished import or restore refuses before the existence
		// check, even beside an existing tree: publishing over it would bury
		// the nodes its intent recorded. Replace is the operator's explicit
		// choice and skips this.
		if err := pendingImport(storeFolder{path: folder.Name(), shown: folder.Name()}); err != nil {
			return nil, err
		}
		for _, name := range []string{treeName, blobName} {
			if err := nodeStat(folder, name); err == nil {
				return nil, fmt.Errorf("database already exists: %s: %w", filepath.Join(folder.Name(), name), fs.ErrExist)
			} else if !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
	}
	if replace {
		for _, name := range []string{treeName, blobName} {
			node, err := openNode(folder, name, name == treeName)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if name == treeName {
				tree := &treeEncoding{root: node, folder: folder, lock: treeName}
				if _, err := tree.list(""); err != nil {
					return nil, errors.Join(err, node.Close())
				}
			}
			if err := node.Close(); err != nil {
				return nil, err
			}
		}
	}
	stage, err := makeStage(folder, initStagePrefix)
	if err != nil {
		return nil, err
	}
	published := false
	defer func() {
		if !published {
			retErr = errors.Join(retErr, removeStage(folder, stage))
		}
	}()
	stageFolder, err := duplicateFolder(folder)
	if err != nil {
		return nil, err
	}
	result, err := openTree(stageFolder, stage, treeName, nil, false)
	if err != nil {
		return nil, errors.Join(err, stageFolder.Close())
	}
	if err := populate(result); err != nil {
		return nil, errors.Join(err, result.Close())
	}
	if err := result.tree.barrier(result.tree.root); err != nil {
		return nil, errors.Join(err, result.Close())
	}
	if err := discardRestartFiles(folder); err != nil {
		return nil, errors.Join(err, result.Close())
	}
	if replace {
		for _, name := range []string{treeName, blobName} {
			if err := nodeStat(folder, name); err == nil {
				if err := moveAside(folder, name); err != nil {
					return nil, errors.Join(err, result.Close())
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return nil, errors.Join(err, result.Close())
			}
		}
	}
	if err := zefs.RenameNoReplace(folder, stage, treeName); err != nil {
		return nil, errors.Join(err, result.Close())
	}
	published = true
	if err := folder.Sync(); err != nil {
		return nil, errors.Join(err, result.Close())
	}
	if err := result.tree.published(treeName); err != nil {
		return nil, errors.Join(err, result.Close())
	}
	result.owner = owner
	if err := folder.Close(); err != nil {
		return nil, errors.Join(err, result.Close())
	}
	return result, nil
}

// moveAside renames name to a stamped .replaced- sibling and syncs the folder,
// so a replace never unlinks the tree or blob it supersedes.
func moveAside(folder *os.File, name string) error {
	backup := name + replacedInfix + time.Now().Format("20060102T150405.000000000")
	if err := zefs.RenameNoReplace(folder, name, backup); err != nil {
		return err
	}
	return folder.Sync()
}

// WriteConfigFile atomically publishes the explicitly selected loose config at
// path, not a storage backend, through s, the store that records it. Its
// caller owns source-conflict detection and commit intent.
//
// For a live tree the frame is staged under the store's lock name, so the next
// owner open sweeps a frame a crash leaves. That is only sound while s holds
// the owner lock and path sits in the store's own folder, so both are refused
// otherwise. A memory store has no folder, no lock and no sweep: its frame
// takes the reserved name stageName gives an empty lock, which no sweep
// matches, so a crash leftover of it stays (storage-backends.md).
func WriteConfigFile(s Storage, path string, data []byte) error {
	return writeConfigFile(s, path, data, func(file *os.File) error { return file.Sync() })
}

// writeConfigFile is WriteConfigFile with its barrier as a parameter, so a test
// can see the frame it stages; every production caller passes (*os.File).Sync.
func writeConfigFile(s Storage, path string, data []byte, syncFile func(*os.File) error) error {
	owned, ok := ownedStore(s)
	if !ok {
		return notLiveTree(path)
	}
	// writer, held shared, keeps Close from releasing the folder and the owner
	// lock while the frame is staged under that lock's name. It is not mu: the
	// write syncs, and a Release waiting on mu behind them would hold every
	// unguarded read back too (store).
	owned.writer.RLock()
	defer owned.writer.RUnlock()
	return writeConfigFileUnderLock(owned, path, nil, data, syncFile)
}

// publishRestoredConfigFile MUST run with the configuration writer held.
// It checks the loose file again by the retained parent just before writing.
func publishRestoredConfigFile(s Storage, path string, expected, data []byte) error {
	owned, ok := ownedStore(s)
	if !ok {
		return notLiveTree(path)
	}
	if owned.tree == nil {
		return notLiveTree(path)
	}
	return writeConfigFileUnderLock(owned, path, &expected, data, func(file *os.File) error { return file.Sync() })
}

func writeConfigFileUnderLock(owned *store, path string, expected *[]byte, data []byte, syncFile func(*os.File) error) error {
	if owned.closed {
		return fmt.Errorf("publish config %s: its store is already closed: %w; publish before the daemon closes it", path, fs.ErrClosed)
	}
	lock, err := configStageLock(owned, path)
	if err != nil {
		return err
	}
	parent, name, err := openConfigParent(owned, path)
	if err != nil {
		return err
	}
	defer parent.Close() //nolint:errcheck // The directory barrier reports publication errors.
	if expected != nil {
		current, err := readConfigLeaf(parent, name)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, *expected) {
			return fmt.Errorf("explicit config changed externally: %s", path)
		}
		if bytes.Equal(current, data) {
			// The previous rename may have lost its directory barrier.
			return syncFile(parent)
		}
		return installBytesChecked(parent, parent, lock, name, data, syncFile, func() error {
			current, err := readConfigLeaf(parent, name)
			if err != nil {
				return err
			}
			if !bytes.Equal(current, *expected) {
				return fmt.Errorf("explicit config changed externally: %s", path)
			}
			return nil
		})
	}
	return installBytes(parent, parent, lock, name, data, syncFile)
}

// readRestoredConfigFile MUST run with the configuration writer held. It
// refuses any target whose owner could not later publish the retained file.
func readRestoredConfigFile(s Storage, path string) ([]byte, error) {
	owned, ok := ownedStore(s)
	if !ok {
		return nil, notLiveTree(path)
	}
	if owned.tree == nil {
		return nil, notLiveTree(path)
	}
	if _, err := configStageLock(owned, path); err != nil {
		return nil, err
	}
	parent, name, err := openConfigParent(owned, path)
	if err != nil {
		return nil, err
	}
	data, err := readConfigLeaf(parent, name)
	return data, errors.Join(err, parent.Close())
}

func openConfigParent(owned *store, path string) (*os.File, string, error) {
	dir, name, err := splitStorePath(path)
	if err != nil {
		return nil, "", err
	}
	if isRestartFile(name) {
		return nil, "", fmt.Errorf("publish config %s: the store reserves this name for local restart state: %w", path, errors.ErrUnsupported)
	}
	parent, err := openFolder(dir)
	if err != nil {
		return nil, "", err
	}
	if owned.tree != nil {
		same, err := sameNode(parent, owned.tree.folder)
		if err != nil {
			return nil, "", errors.Join(fmt.Errorf("publish config %s: %w", path, err), parent.Close())
		}
		if !same {
			return nil, "", errors.Join(fmt.Errorf("publish config %s: it is not in the store folder %s, so the store's owner lock does not cover its staged write; start ze with the config file in %s", path, owned.tree.folder.Name(), owned.tree.folder.Name()), parent.Close())
		}
	}
	return parent, name, nil
}

func readConfigLeaf(parent *os.File, name string) ([]byte, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), filepath.Join(parent.Name(), name))
	info, err := file.Stat()
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, errors.Join(errors.New("explicit config is not a regular file"), file.Close())
	}
	data, err := io.ReadAll(file)
	return data, errors.Join(err, file.Close())
}

// configStageLock answers the lock name a loose config's frame is staged
// under: the live tree's lock, or "" for a memory store, which holds none. A
// blob store and a read-only tree are refused. The caller MUST hold owned.writer.
func configStageLock(owned *store, path string) (string, error) {
	if owned.tree == nil {
		if owned.blob != nil {
			return "", notLiveTree(path)
		}
		return "", nil
	}
	if owned.owner == nil {
		return "", fmt.Errorf("publish config %s: the store is open read-only, so it does not hold the owner lock; publish through the daemon that owns %s", path, owned.tree.folder.Name())
	}
	return owned.tree.lock, nil
}

// notLiveTree refuses a config publication whose store is no live tree.
func notLiveTree(path string) error {
	return fmt.Errorf("publish config %s: its store is not a live tree, so no owner lock covers the write; start ze with the config file in its store folder", path)
}

// sameNode answers whether two open descriptors name the same inode.
func sameNode(a, b *os.File) (bool, error) {
	var first, second unix.Stat_t
	if err := unix.Fstat(int(a.Fd()), &first); err != nil {
		return false, err
	}
	if err := unix.Fstat(int(b.Fd()), &second); err != nil {
		return false, err
	}
	if first.Dev != second.Dev {
		return false, nil
	}
	return first.Ino == second.Ino, nil
}
