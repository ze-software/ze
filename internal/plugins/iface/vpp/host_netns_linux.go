// Design: docs/research/vpp-deployment-reference.md -- the network namespace of the LCP TAPs
// Overview: host_netns.go -- the seams this file answers

//go:build linux

package ifacevpp

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// hostIPv6Conf holds the IPv6 settings of each device. The kernel answers for the
// namespace of the thread that opens a file in it.
const hostIPv6Conf = "/proc/sys/net/ipv6/conf"

// inHostNetns runs work in the network namespace called name, and returns when it
// is done. An empty name is the namespace Ze runs in, where work runs on the
// calling thread.
func inHostNetns(name string, work func() error) error {
	if name == "" {
		return work()
	}
	done := make(chan error, 1)
	go hostNetnsWorker(name, work, done)
	return <-done
}

// hostNetnsWorker does one piece of work and ends. It never leaves the namespace
// it enters: it ends while it is locked to its thread, so Go discards the thread,
// and no other goroutine can run in that namespace. The caller waits for done,
// which has room for the one answer.
func hostNetnsWorker(name string, work func() error, done chan<- error) {
	runtime.LockOSThread() // No UnlockOSThread: see above.
	done <- workInNetns(name, work)
}

func workInNetns(name string, work func() error) error {
	if err := vppcomp.ValidateLCPNetns(name); err != nil {
		return err
	}
	namespace, err := unix.Open(filepath.Join(lcpNetnsDir, name), unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open the network namespace %q: %w", name, err)
	}
	if err := errors.Join(unix.Setns(namespace, unix.CLONE_NEWNET), unix.Close(namespace)); err != nil {
		return fmt.Errorf("enter the network namespace %q: %w", name, err)
	}
	return work()
}

// hostDevice looks for a device in the namespace of the calling thread. The
// kernel finds one by an alternative name too, which also keeps a new device from
// having that name.
func hostDevice(name string) (index int, found bool, err error) {
	handle, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		return 0, false, fmt.Errorf("look for the Linux device %q: %w", name, err)
	}
	defer handle.Close()
	link, err := handle.LinkByName(name)
	if err != nil {
		if _, absent := errors.AsType[netlink.LinkNotFoundError](err); absent {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("look for the Linux device %q: %w", name, err)
	}
	return link.Attrs().Index, true, nil
}

// hostDeviceDown sets the Linux device called name administratively down in the
// namespace of the calling thread. wasUp is true only when the device existed
// and had IFF_UP set before this call.
func hostDeviceDown(name string) (wasUp bool, err error) {
	handle, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		return false, fmt.Errorf("bring down the Linux device %q: %w", name, err)
	}
	defer handle.Close()
	link, err := handle.LinkByName(name)
	if err != nil {
		if _, absent := errors.AsType[netlink.LinkNotFoundError](err); absent {
			return false, nil
		}
		return false, fmt.Errorf("look for the Linux device %q: %w", name, err)
	}
	if link.Attrs().Flags&net.FlagUp == 0 {
		return false, nil
	}
	if err := handle.LinkSetDown(link); err != nil {
		if _, absent := errors.AsType[netlink.LinkNotFoundError](err); absent {
			return false, nil
		}
		return false, fmt.Errorf("bring down the Linux device %q: %w", name, err)
	}
	return true, nil
}

// setHostIPv6 writes one IPv6 setting of a device in the namespace of the calling
// thread, and reads it back. The caller MUST have checked device and leaf, which
// become parts of a path.
func setHostIPv6(device, leaf, value string) error {
	path := filepath.Join(hostIPv6Conf, device, leaf)
	setting, err := os.OpenFile(path, os.O_WRONLY, 0) //nolint:gosec // G304: WriteHostSideSetting checked device and leaf
	if err != nil {
		return err
	}
	_, err = setting.WriteString(value)
	if err := errors.Join(err, setting.Close()); err != nil {
		return err
	}
	held, err := os.ReadFile(path) //nolint:gosec // G304: the path written above
	if err != nil {
		return err
	}
	if got := strings.TrimSpace(string(held)); got != value {
		return fmt.Errorf("the kernel holds %q in %s after %q was written", got, path, value)
	}
	return nil
}
