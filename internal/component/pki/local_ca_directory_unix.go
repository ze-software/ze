// Design: docs/architecture/pki/pki-store.md -- configured CA directory ownership and publication.
// Related: local_ca_source.go -- the directory is opened only for inspection and initial creation.

//go:build linux || darwin || freebsd

package pki

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	localCACertFile = "ca-cert.pem"
	localCAKeyFile  = "ca-key.pem"
)

func inspectLocalCADirectory(path string) (root *Root, present bool, retErr error) {
	directory, err := zefs.OpenDirectory(path, false)
	if errors.Is(err, fs.ErrNotExist) {
		if err := inspectMissingLocalCADirectory(path, err); err != nil {
			return nil, false, err
		}
		return nil, false, nil
	}
	if err != nil {
		return nil, false, localCADirectoryError(path, err)
	}
	defer func() { retErr = errors.Join(retErr, directory.Close()) }()
	if err := validateLocalCANode(directory, unix.S_IFDIR); err != nil {
		return nil, false, err
	}
	if err := lockLocalCADirectory(directory, unix.LOCK_SH); err != nil {
		return nil, false, err
	}
	root, present, err = readLocalCADirectory(directory)
	if err != nil {
		return nil, false, err
	}
	if present {
		return root, true, nil
	}
	if err := checkLocalCAGenerationAccess(directory); err != nil {
		return nil, false, err
	}
	return nil, false, nil
}

// The walker names the existing parent of the first missing component. Pin
// that parent with the same no-follow walk before testing access. Activation
// repeats its own secure walk, since this check grants no future permission.
func inspectMissingLocalCADirectory(path string, err error) (retErr error) {
	missing, ok := errors.AsType[*zefs.ComponentError](err)
	if !ok {
		return localCADirectoryError(path, err)
	}
	parent, err := zefs.OpenDirectory(missing.Parent, false)
	if err != nil {
		return localCADirectoryError(path, err)
	}
	defer func() { retErr = errors.Join(retErr, parent.Close()) }()
	return checkLocalCAGenerationAccess(parent)
}

func checkLocalCAGenerationAccess(directory *os.File) error {
	err := unix.Faccessat(int(directory.Fd()), ".", unix.W_OK|unix.X_OK, unix.AT_EACCESS)
	if err == nil {
		return nil
	}
	return opererr.Wrap(err, "cannot create the local CA pair under "+directory.Name(),
		"initial generation requires write and search access for the startup account",
		"grant the startup account write and search access or configure a private pki local-ca location with a complete pair")
}

func activateLocalCADirectory(path string) (root *Root, retErr error) {
	directory, err := openLocalCADirectoryForActivation(path)
	if err != nil {
		return nil, err
	}
	defer func() { retErr = errors.Join(retErr, directory.Close()) }()
	if err := validateLocalCANode(directory, unix.S_IFDIR); err != nil {
		return nil, err
	}
	if err := lockLocalCADirectory(directory, unix.LOCK_EX); err != nil {
		return nil, err
	}
	root, present, err := readLocalCADirectory(directory)
	if err != nil {
		return nil, err
	}
	if present {
		return root, nil
	}
	if err := checkLocalCAGenerationAccess(directory); err != nil {
		return nil, err
	}
	if err := CheckLegacyLocalCA(); err != nil {
		return nil, err
	}
	root, cert, key, err := generateRoot(rootValidity)
	if err != nil {
		return nil, localCADirectoryError(path, err)
	}
	if err := publishLocalCAFile(directory, localCACertFile, cert); err != nil {
		return nil, localCADirectoryError(path, err)
	}
	if err := publishLocalCAFile(directory, localCAKeyFile, key); err != nil {
		return nil, localCADirectoryError(path, err)
	}
	caLog().Info("generated local CA root in configured directory", "directory", path)
	return explicitLocalCA(root)
}

func openLocalCADirectoryForActivation(path string) (*os.File, error) {
	directory, err := zefs.OpenDirectory(path, false)
	if errors.Is(err, fs.ErrNotExist) {
		if guardErr := CheckLegacyLocalCA(); guardErr != nil {
			return nil, guardErr
		}
		directory, err = zefs.OpenDirectory(path, true)
	}
	if err != nil {
		return nil, localCADirectoryError(path, err)
	}
	return directory, nil
}

func lockLocalCADirectory(directory *os.File, mode int) error {
	// Lock the open directory itself. No lock file can be replaced between
	// inspection and publication. Concurrent starts read the published pair
	// after its writer releases the lock.
	err := unix.Flock(int(directory.Fd()), mode)
	for errors.Is(err, unix.EINTR) {
		err = unix.Flock(int(directory.Fd()), mode)
	}
	if err != nil {
		return opererr.Wrap(err, "cannot lock the local CA directory at "+directory.Name(),
			"the local CA directory must support a filesystem lock",
			"use a private directory on a filesystem that supports directory locks")
	}
	return nil
}

// readLocalCADirectory reports presence only for a complete, verified pair.
// When both files are absent it returns no root and no error.
func readLocalCADirectory(directory *os.File) (root *Root, present bool, err error) {
	pair, err := readLocalCAPair(func(name string) ([]byte, error) {
		return readLocalCAFile(directory, filepath.Base(name))
	}, filepath.Join(directory.Name(), localCACertFile), filepath.Join(directory.Name(), localCAKeyFile), false)
	if err != nil {
		return nil, false, err
	}
	if pair.absent {
		return nil, false, nil
	}
	cert, certRest := decodeLocalCAPEM(pair.cert)
	key, keyRest := decodeLocalCAPEM(pair.key)
	if !expectedLocalCABlock(cert, certRest, pemBlockCertificate) {
		return nil, false, localCADirectoryError(directory.Name(), fmt.Errorf("%s does not contain exactly one certificate PEM block", localCACertFile))
	}
	if !expectedLocalCABlock(key, keyRest, pemBlockPrivateKey) {
		return nil, false, localCADirectoryError(directory.Name(), fmt.Errorf("%s does not contain exactly one PKCS#8 private key PEM block", localCAKeyFile))
	}
	root, err = parseRootBlocks(cert, key)
	if err != nil {
		return nil, false, localCADirectoryError(directory.Name(), err)
	}
	root, err = explicitLocalCA(root)
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return nil, false, opererr.Wrap(refusal.Unwrap(), refusal.Problem()+" at "+directory.Name(),
			refusal.Why(), refusal.Fix())
	}
	if err != nil {
		return nil, false, err
	}
	return root, true, nil
}

func readLocalCAFile(directory *os.File, name string) (data []byte, retErr error) {
	fd, err := unix.Openat(int(directory.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), filepath.Join(directory.Name(), name))
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	if err := validateLocalCANode(file, unix.S_IFREG); err != nil {
		return nil, err
	}
	data, err = io.ReadAll(io.LimitReader(file, localCAMaterialMax+1))
	if err != nil {
		return nil, err
	}
	if len(data) > localCAMaterialMax {
		return nil, fmt.Errorf("%s exceeds the 1 MiB CA file limit", file.Name())
	}
	return data, nil
}

func validateLocalCANode(file *os.File, kind uint32) error {
	var stat unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
		return localCADirectoryError(file.Name(), err)
	}
	mode := uint32(stat.Mode) //nolint:unconvert // Unix modes are uint16 on Darwin and FreeBSD.
	if mode&unix.S_IFMT != kind {
		return opererr.New("unsafe local CA node at "+file.Name(),
			"CA material requires regular files in a private directory",
			"point pki local-ca location at a private directory containing regular PEM files")
	}
	if int(stat.Uid) != os.Geteuid() {
		var detail textbuf.Buffer
		return opererr.New("the boot account does not own "+file.Name(),
			detail.Str("the account running this check is UID ").Int(int64(os.Geteuid())).Str(" and the owner is UID ").Uint32(stat.Uid).String(),
			"run the check as the daemon startup account and place the CA under that account's ownership")
	}
	if mode&0o7077 != 0 {
		fixMode := "0600"
		if kind == unix.S_IFDIR {
			fixMode = "0700"
		}
		return opererr.New("unsafe local CA permissions at "+file.Name(),
			"the mode grants group or other access or sets a special mode bit",
			"set the permissions on this path to mode "+fixMode)
	}
	return nil
}

// publishLocalCAFile publishes a fully written file without replacing anything
// at the chosen address. The caller MUST hold the directory's exclusive lock.
func publishLocalCAFile(directory *os.File, name string, data []byte) (retErr error) {
	stage := ".ze-ca-staging-" + rand.Text()
	fd, err := unix.Openat(int(directory.Fd()), stage, unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("stage %s: %w", name, err)
	}
	defer func() {
		err := unix.Unlinkat(int(directory.Fd()), stage, 0)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			retErr = errors.Join(retErr, fmt.Errorf("remove unpublished stage %s: %w", stage, err))
		}
	}()
	file := os.NewFile(uintptr(fd), stage)
	if err := writeLocalCAStage(file, data); err != nil {
		return fmt.Errorf("stage %s: %w", name, err)
	}
	if err := zefs.RenameNoReplace(directory, stage, name); err != nil {
		return fmt.Errorf("publish %s: %w", name, err)
	}
	return directory.Sync()
}

func writeLocalCAStage(file *os.File, data []byte) (retErr error) {
	defer func() { retErr = errors.Join(retErr, file.Close()) }()
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}

func localCADirectoryError(path string, cause error) error {
	return opererr.Wrap(cause, "the local CA directory source at "+path+" is unavailable",
		"the daemon needs an owner-only directory containing a matching regular PEM certificate and key",
		"repair the directory or file identified by the error, or configure pki local-ca with a verified pair")
}
