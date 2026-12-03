// Design: docs/architecture/cli/plugin-modes.md -- trusted service executables.

package systemd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
)

// trustedExecutable checks every existing path component of the service
// executable and, for a versioned installation (<prefix>/bin/ze or
// <prefix>/lib/ze/<release>/ze), the Ze home and installed version directories
// beneath it (Q-4 (a), AC-49).
//
// Unit files, drop-ins, the launcher <prefix>/bin/ze, and every directory above
// <prefix>/lib/ze MUST be owned by root. Under <prefix>/lib/ze, the Ze home and
// version directories MAY be owned by root or the ze service user. Symlinks and
// group/other write bits (0o022) are refused everywhere.
func (service nativeService) trustedExecutable(path string) error {
	prefix, release, isZeLayout := installlayout.PrefixFromBinary(path)
	if !isZeLayout {
		return service.trustedPath(path, false, true)
	}

	launcher := installlayout.LauncherPath(prefix)
	if err := service.trustedPath(launcher, false, true); err != nil {
		return err
	}
	return service.trustedVersionTree(prefix, release)
}

// trustedVersionTree checks every ancestor above <prefix>/lib/ze as root-only,
// then checks <prefix>/lib/ze and its version directories under the versioned
// owner rule (root or ze service user).
func (service nativeService) trustedVersionTree(prefix, release string) error {
	zeHome := installlayout.ZeHome(prefix)
	parentDir := filepath.Dir(zeHome)
	if err := service.trustedPath(parentDir, false, false); err != nil {
		return err
	}

	homeInfo, err := service.rt.ops.lstat(zeHome)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := service.trustedNodeWithPolicy(zeHome, homeInfo, true); err != nil {
		return err
	}
	if !homeInfo.IsDir() {
		var tb textbuf.Buffer
		tb.Str("service Ze home ").Str(zeHome).Str(" is not a directory; select a protected --prefix")
		return errors.New(tb.String())
	}

	checked := make(map[string]bool)
	if release != "" {
		if err := service.trustedVersionDir(zeHome, release); err != nil {
			return err
		}
		checked[release] = true
	}

	entries, err := service.rt.ops.readDir(zeHome)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !version.IsValidRelease(name) {
			continue
		}
		if checked[name] {
			continue
		}
		if err := service.trustedVersionDir(zeHome, name); err != nil {
			return err
		}
	}
	return nil
}

func (service nativeService) trustedVersionDir(zeHome, release string) error {
	verDir := filepath.Join(zeHome, release)
	dirInfo, err := service.rt.ops.lstat(verDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := service.trustedNodeWithPolicy(verDir, dirInfo, true); err != nil {
		return err
	}
	if !dirInfo.IsDir() {
		var tb textbuf.Buffer
		tb.Str("service version directory ").Str(verDir).Str(" is not a directory; remove the invalid entry")
		return errors.New(tb.String())
	}

	binPath := filepath.Join(verDir, installlayout.BinaryName)
	binInfo, err := service.rt.ops.lstat(binPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := service.trustedNodeWithPolicy(binPath, binInfo, true); err != nil {
		return err
	}
	if !binInfo.Mode().IsRegular() {
		var tb textbuf.Buffer
		tb.Str("service executable ").Str(binPath).Str(" is not regular; select a protected --prefix")
		return errors.New(tb.String())
	}
	return nil
}

// trustedPath checks every existing path component from root down to path. A
// missing suffix can be created by the root installer only beneath an already
// trusted directory.
func (service nativeService) trustedPath(path string, allowServiceOwner, leafIsRegular bool) error {
	current := string(filepath.Separator)
	root, err := service.rt.ops.lstat(current)
	if err != nil {
		return err
	}
	if err := service.trustedNodeWithPolicy(current, root, false); err != nil {
		return err
	}
	parts := strings.Split(strings.TrimPrefix(path, current), current)
	for i, part := range parts {
		if part == ".." {
			return errors.New("service executable path contains a parent component; choose --prefix /opt/ze")
		}
		if part != "" {
			current = filepath.Join(current, part)
		}
		info, err := service.rt.ops.lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		} // The root installer creates this absent suffix.
		if err != nil {
			return err
		}
		if err := service.trustedNodeWithPolicy(current, info, allowServiceOwner); err != nil {
			return err
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				var tb textbuf.Buffer
				tb.Str("service executable ancestor ").Str(current).Str(" is not a directory; select a protected --prefix")
				return errors.New(tb.String())
			}
			continue
		}
		if leafIsRegular {
			if !info.Mode().IsRegular() {
				var tb textbuf.Buffer
				tb.Str("service executable ").Str(current).Str(" is not regular; select a protected --prefix")
				return errors.New(tb.String())
			}
		} else {
			if !info.IsDir() {
				var tb textbuf.Buffer
				tb.Str("service directory ").Str(current).Str(" is not a directory; select a protected --prefix")
				return errors.New(tb.String())
			}
		}
	}
	return nil
}

func (service nativeService) trustedNode(path string, info fs.FileInfo) error {
	return service.trustedNodeWithPolicy(path, info, false)
}

func (service nativeService) trustedNodeWithPolicy(path string, info fs.FileInfo, allowServiceOwner bool) error {
	if info.Mode()&os.ModeSymlink != 0 {
		var tb textbuf.Buffer
		tb.Str("service path ").Str(path).Str(" is a symbolic link; select a protected --prefix or --no-service")
		return errors.New(tb.String())
	}
	uid, err := service.rt.ops.owner(info)
	if err != nil {
		return err
	}
	if uid != 0 {
		if !allowServiceOwner {
			var tb textbuf.Buffer
			tb.Str("service path ").Str(path).Str(" is owned by uid ").Uint(uint64(uid)).
				Str(" (must be root); select a root-owned --prefix such as /opt/ze, or --no-service")
			return errors.New(tb.String())
		}
		serviceUID, found, lookupErr := service.rt.ops.lookupUserUID(serviceUser)
		if lookupErr != nil {
			return lookupErr
		}
		if !found {
			var tb textbuf.Buffer
			tb.Str("service path ").Str(path).Str(" is owned by uid ").Uint(uint64(uid)).
				Str(" (must be root or ").Str(serviceUser).Str("); restore ownership before installing")
			return errors.New(tb.String())
		}
		if uid != serviceUID {
			var tb textbuf.Buffer
			tb.Str("service path ").Str(path).Str(" is owned by uid ").Uint(uint64(uid)).
				Str(" (must be root or ").Str(serviceUser).Str(" uid ").Uint(uint64(serviceUID)).
				Str("); restore ownership before installing")
			return errors.New(tb.String())
		}
	}
	if info.Mode().Perm()&0o022 != 0 {
		var tb textbuf.Buffer
		tb.Str("service path ").Str(path).Str(" is writable by another account; select a protected --prefix such as /opt/ze, or --no-service")
		return errors.New(tb.String())
	}
	return nil
}
