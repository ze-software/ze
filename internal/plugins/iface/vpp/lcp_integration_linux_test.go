// Design: docs/research/vpp-deployment-reference.md -- the network namespace of the LCP TAPs
// Related: host_netns_linux.go -- the worker under test

//go:build integration && linux

package ifacevpp

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

// makeNamedNetns makes a network namespace that holds a device called device, and
// answers its name and the index of the device. Ze finds it in lcpNetnsDir.
func makeNamedNetns(t *testing.T, device string) (name string, index int) {
	t.Helper()
	if err := os.MkdirAll(lcpNetnsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	name = "ze-pair-" + strconv.Itoa(os.Getpid())
	path := filepath.Join(lcpNetnsDir, name)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Unmount(path, unix.MNT_DETACH); err != nil && !errors.Is(err, unix.EINVAL) {
			t.Error(err)
		}
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
	})
	made := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // Never unlocked: Go discards the thread with its namespace.
		made <- func() error {
			handle, err := netns.New()
			if err != nil {
				return err
			}
			if err := handle.Close(); err != nil {
				return err
			}
			if err := unix.Mount("/proc/thread-self/ns/net", path, "none", unix.MS_BIND, ""); err != nil {
				return err
			}
			if err := netlink.LinkAdd(&netlink.Dummy{Name: device}); err != nil {
				return err
			}
			link, err := netlink.LinkByName(device)
			if err != nil {
				return err
			}
			index = link.Attrs().Index
			return nil
		}()
	}()
	err := <-made
	if errors.Is(err, unix.EPERM) {
		t.Skip("CAP_SYS_ADMIN and CAP_NET_ADMIN are required to make a network namespace")
	}
	if err != nil {
		t.Fatal(err)
	}
	return name, index
}

// TestPairSettingsInNamedNamespace covers the look and the write in a namespace
// that Ze does not run in.
//
// VALIDATES: AC-18 -- the device is found with its own index, the setting is written
// there and read back, and a write or a read back that fails is an error.
// PREVENTS: Ze looking or writing where it runs, and a thread left in the other
// namespace, on which any goroutine of Ze could then run.
// MUTATION: red when inHostNetns runs the work without workInNetns.
func TestPairSettingsInNamedNamespace(t *testing.T) {
	const device = "zepair0"
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	before, err := os.Readlink("/proc/thread-self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	name, want := makeNamedNetns(t, device)

	index, found, err := lookHostDevice(name, device)
	if err != nil || !found || index != want {
		t.Fatalf("lookHostDevice = %d, %t, %v, want index %d", index, found, err, want)
	}
	if _, found, err := lookHostDevice(name, "zeabsent0"); err != nil || found {
		t.Errorf("a device that is not there: found %t, error %v", found, err)
	}
	if _, found, err := lookHostDevice("", device); err != nil || found {
		t.Errorf("the device in Ze's own namespace: found %t, error %v", found, err)
	}

	for _, value := range []string{"0", "1", "0"} {
		if err := writeHostSetting(name, device, "autoconf", value); err != nil {
			t.Fatalf("write autoconf %s: %v", value, err)
		}
	}
	if err := writeHostSetting(name, "zeabsent0", "autoconf", "0"); err == nil {
		t.Error("the write for a device that is not there succeeded")
	}
	// The kernel takes a leading zero and reports the number without it.
	if err := writeHostSetting(name, device, "autoconf", "01"); err == nil {
		t.Error("a value the kernel does not report back was taken as written")
	}
	if err := openHostNetns(name + "-absent"); err == nil {
		t.Error("a namespace that does not exist opened")
	}

	after, err := os.Readlink("/proc/thread-self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("the caller is in %s, and was in %s", after, before)
	}
}
