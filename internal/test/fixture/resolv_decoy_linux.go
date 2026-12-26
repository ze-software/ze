//go:build linux

// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: resolv_decoy.go -- platform-independent decoy UDP server and self-check
// Related: internal/test/userns/userns_linux.go -- unprivileged user+net+mount namespace

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/test/userns"
)

const (
	hostResolvConfPath        = "/etc/resolv.conf"
	resolvDecoyMountNSEnv     = "ZE_RESOLV_DECOY_IN_MOUNTNS"
	resolvDecoyUsernsChildEnv = "ZE_TEST_USERNS_CHILD"
)

// enterResolvDecoyMountNS re-executes the fixture command inside a private
// Linux mount namespace when invoked outside one, keeping the caller's network
// namespace so test peers and DNS stubs remain reachable. When already inside
// a private mount namespace (re-exec child or userns.Enter child), it returns
// (false, nil) so the caller proceeds with bind-mounting /etc/resolv.conf.
func enterResolvDecoyMountNS(ctx context.Context, stdout, stderr io.Writer) (bool, error) {
	if os.Getenv(resolvDecoyMountNSEnv) == "1" {
		return false, nil
	}
	if os.Getenv(resolvDecoyUsernsChildEnv) == "1" {
		return false, nil
	}

	cmd := exec.CommandContext(ctx, os.Args[0], os.Args[1:]...) //nolint:gosec // re-executes self inside a private mount namespace
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = append(os.Environ(), resolvDecoyMountNSEnv+"=1")
	if os.Getuid() == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags: syscall.CLONE_NEWNS,
		}
	} else {
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		}
	}
	if err := cmd.Run(); err != nil {
		return true, fmt.Errorf("dns/resolv-decoy mount namespace child: %w", err)
	}
	return true, nil
}

// EnterResolvDecoyUserns re-executes the calling Linux Go test in a private
// user, network, and mount namespace so binding 127.0.0.53:53 and bind-mounting
// /etc/resolv.conf require no host privilege. It MUST be the first statement of
// a top-level test, matching userns.Enter.
func EnterResolvDecoyUserns(t *testing.T) bool {
	t.Helper()
	return userns.Enter(t)
}

// mountResolvConf writes content to a temporary file, ensures mount propagation
// on / is private, bind-mounts the file onto /etc/resolv.conf, and reads
// /etc/resolv.conf back to verify the mount took effect.
func mountResolvConf(content string) (func() error, error) {
	tmpFile, err := os.CreateTemp("", "ze-decoy-resolv-*.conf")
	if err != nil {
		return nil, fmt.Errorf("resolv decoy: create temp resolv.conf: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupFile := func() {
		_ = os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup of temp decoy file
	}

	if _, err := tmpFile.WriteString(content); err != nil {
		_ = tmpFile.Close() //nolint:errcheck // cleanup after write error
		cleanupFile()
		return nil, fmt.Errorf("resolv decoy: write temp resolv.conf: %w", err)
	}
	if err := tmpFile.Chmod(0o644); err != nil { //nolint:gosec // /etc/resolv.conf must be readable by unprivileged child processes
		_ = tmpFile.Close() //nolint:errcheck // cleanup after chmod error
		cleanupFile()
		return nil, fmt.Errorf("resolv decoy: chmod temp resolv.conf: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		cleanupFile()
		return nil, fmt.Errorf("resolv decoy: close temp resolv.conf: %w", err)
	}

	// Ensure bind-mounts stay private to this mount namespace.
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		cleanupFile()
		return nil, fmt.Errorf("resolv decoy: make / private (enter a user+mount namespace via EnterResolvDecoyUserns first): %w", err)
	}

	if err := ensureResolvMountTarget(hostResolvConfPath); err != nil {
		cleanupFile()
		return nil, err
	}

	if err := syscall.Mount(tmpPath, hostResolvConfPath, "", syscall.MS_BIND, ""); err != nil {
		cleanupFile()
		return nil, fmt.Errorf("resolv decoy: bind-mount %s onto %s: %w", tmpPath, hostResolvConfPath, err)
	}

	// Verify fail-closed that /etc/resolv.conf now reads back identically.
	got, err := os.ReadFile(hostResolvConfPath) //nolint:gosec // fixed /etc/resolv.conf path inside private mount namespace
	if err != nil {
		_ = syscall.Unmount(hostResolvConfPath, syscall.MNT_DETACH) //nolint:errcheck // cleanup after readback failure
		cleanupFile()
		return nil, fmt.Errorf("resolv decoy: read back %s after mount: %w", hostResolvConfPath, err)
	}
	if string(got) != content {
		_ = syscall.Unmount(hostResolvConfPath, syscall.MNT_DETACH) //nolint:errcheck // cleanup after readback mismatch
		cleanupFile()
		return nil, fmt.Errorf("resolv decoy: %s content mismatch after bind-mount (got %q, want %q)", hostResolvConfPath, string(got), content)
	}

	return func() error {
		unmountErr := syscall.Unmount(hostResolvConfPath, syscall.MNT_DETACH)
		removeErr := os.Remove(tmpPath)
		if errors.Is(removeErr, os.ErrNotExist) {
			removeErr = nil
		}
		if unmountErr != nil {
			unmountErr = fmt.Errorf("resolv decoy: unmount %s: %w", hostResolvConfPath, unmountErr)
		}
		return errors.Join(unmountErr, removeErr)
	}, nil
}

// ensureResolvMountTarget handles hosts where /etc/resolv.conf is a symlink
// whose target (such as /run/systemd/resolve/stub-resolv.conf) disappeared
// behind a fresh private tmpfs on /run inside the user namespace.
func ensureResolvMountTarget(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	info, lstatErr := os.Lstat(path)
	if lstatErr != nil {
		return fmt.Errorf("resolv decoy: stat %s: %w", path, lstatErr)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("resolv decoy: %s is missing and not a symlink", path)
	}
	target, err := os.Readlink(path)
	if err != nil {
		return fmt.Errorf("resolv decoy: readlink %s: %w", path, err)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // inside private mount namespace tmpfs
		return fmt.Errorf("resolv decoy: create symlink target dir for %s: %w", target, err)
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // placeholder inside private mount namespace tmpfs
	if err != nil {
		return fmt.Errorf("resolv decoy: create symlink target %s: %w", target, err)
	}
	return f.Close()
}
