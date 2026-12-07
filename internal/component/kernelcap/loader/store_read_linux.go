//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- root pre-step config read against ze-owned store
// Related: cmd_kernel_module.go -- calls readStoredActiveConfig before loading kernel modules
//
// Packaged Linux hosts run `ExecStartPre=+/usr/bin/ze kernel module load` (and
// operators run `sudo ze kernel module load`) as UID 0 so modprobe retains
// CAP_SYS_MODULE, while /etc/ze/database is owned by the unprivileged `ze`
// service user (0700 ze:ze). storage.OpenReadOnly intentionally requires
// st.Uid == os.Geteuid() even for root (docs/architecture/storage-backends.md).
//
// Rather than relaxing storage ownership checks, this helper checks whether the
// caller is root and <storeDir>/database is a genuine 0700 directory owned by
// the `ze` service account, temporarily switches effective credentials to ze:ze
// (which also clears CapEff while preserving CapPrm across Linux threads),
// reads the active configuration through the unchanged storage.OpenReadOnly
// path, and restores root credentials before modprobe runs.

package loader

import (
	"errors"
	"os"
	"os/user"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	serviceAccountName = "ze"
	storeDatabaseName  = "database"
)

type serviceReadHooks struct {
	geteuid      func() int
	lookupUser   func(string) (*user.User, error)
	statDatabase func(storeDir string) (mode uint32, uid, gid int, err error)
	getgroups    func() ([]int, error)
	setgroups    func([]int) error
	setegid      func(int) error
	seteuid      func(int) error
	readDirect   func(storeDir string) ([]byte, string, error)
}

func defaultServiceReadHooks() serviceReadHooks {
	return serviceReadHooks{
		geteuid:      os.Geteuid,
		lookupUser:   user.Lookup,
		statDatabase: statStoreDatabase,
		getgroups:    syscall.Getgroups,
		setgroups:    syscall.Setgroups,
		setegid:      syscall.Setegid,
		seteuid:      syscall.Seteuid,
		readDirect:   readStoredActiveConfigDirect,
	}
}

func readStoredActiveConfig(storeDir string) ([]byte, string, error) {
	return readStoredActiveConfigWithHooks(storeDir, defaultServiceReadHooks())
}

func readStoredActiveConfigWithHooks(storeDir string, h serviceReadHooks) ([]byte, string, error) {
	data, name, err := h.readDirect(storeDir)
	if err == nil {
		return data, name, nil
	}
	if !errors.Is(err, storage.ErrPermissions) {
		return nil, "", err
	}
	if h.geteuid() != 0 {
		return nil, "", err
	}

	zeUID, zeGID, lookupErr := lookupServiceIdentity(h.lookupUser)
	if lookupErr != nil {
		return nil, "", err
	}

	owned, statErr := databaseOwnedByService(storeDir, zeUID, zeGID, h.statDatabase)
	if statErr != nil {
		return nil, "", err
	}
	if !owned {
		return nil, "", err
	}

	origGroups, grpErr := h.getgroups()
	if grpErr != nil {
		return nil, "", err
	}

	if dropErr := dropEffectiveToService(h, zeUID, zeGID, origGroups); dropErr != nil {
		return nil, "", err
	}

	data, name, readErr := h.readDirect(storeDir)
	if restoreErr := restoreEffectiveRoot(h, origGroups); restoreErr != nil {
		return nil, "", opererr.Wrap(restoreErr,
			"cannot restore root credentials after reading configuration store",
			"ze kernel module load must regain root effective credentials before invoking modprobe",
			exampleSudoKernelModuleLoad,
		)
	}
	return data, name, readErr
}

func databaseOwnedByService(
	storeDir string,
	zeUID, zeGID int,
	statFn func(string) (uint32, int, int, error),
) (bool, error) {
	mode, dbUID, dbGID, err := statFn(storeDir)
	if err != nil {
		return false, err
	}
	if mode&unix.S_IFMT != unix.S_IFDIR {
		return false, nil
	}
	if mode&0o7777 != 0o700 {
		return false, nil
	}
	if dbUID != zeUID {
		return false, nil
	}
	return dbGID == zeGID, nil
}

func lookupServiceIdentity(lookup func(string) (*user.User, error)) (int, int, error) {
	u, err := lookup(serviceAccountName)
	if err != nil {
		return 0, 0, err
	}
	if u == nil {
		return 0, 0, errors.New("service user lookup returned nil")
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, err
	}
	if uid <= 0 {
		return 0, 0, errors.New("service user has non-positive UID")
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return 0, 0, err
	}
	if gid <= 0 {
		return 0, 0, errors.New("service user has non-positive GID")
	}
	return uid, gid, nil
}

func statStoreDatabase(storeDir string) (uint32, int, int, error) {
	folder, err := zefs.OpenDirectory(storeDir, false)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = folder.Close() }()

	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_DIRECTORY | unix.O_NONBLOCK | unix.O_CLOEXEC
	fd, err := unix.Openat(int(folder.Fd()), storeDatabaseName, flags, 0)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = unix.Close(fd) }()

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return 0, 0, 0, err
	}
	return st.Mode, int(st.Uid), int(st.Gid), nil
}

func dropEffectiveToService(h serviceReadHooks, zeUID, zeGID int, origGroups []int) error {
	if err := h.setgroups([]int{zeGID}); err != nil {
		return err
	}
	if err := h.setegid(zeGID); err != nil {
		_ = h.setgroups(origGroups)
		return err
	}
	if err := h.seteuid(zeUID); err != nil {
		_ = h.setegid(0)
		_ = h.setgroups(origGroups)
		return err
	}
	return nil
}

func restoreEffectiveRoot(h serviceReadHooks, origGroups []int) error {
	var restoreErr error
	if err := h.seteuid(0); err != nil {
		restoreErr = errors.Join(restoreErr, err)
	}
	if err := h.setegid(0); err != nil {
		restoreErr = errors.Join(restoreErr, err)
	}
	if err := h.setgroups(origGroups); err != nil {
		restoreErr = errors.Join(restoreErr, err)
	}
	return restoreErr
}
