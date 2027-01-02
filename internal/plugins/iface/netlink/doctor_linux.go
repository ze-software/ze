//go:build linux

// Design: ai/rules/repo-maintenance.md -- kernel macvlan capability probe
// Overview: ifacenetlink.go -- package hub
//
// probeMacvlanCapability proves the kernel can create a bridge-mode macvlan by
// actually doing it: create a throwaway dummy parent, create a bridge macvlan
// on it, then delete both. Only a real RTM_NEWLINK proves the kind works --
// builtin modules are invisible in /proc/modules, so inspection cannot (Key
// Design Decision). EPERM (no CAP_NET_ADMIN) is reported distinctly from an
// unsupported kind so the doctor check can give the right advice. Probe devices
// use fixed reserved names and are pre-cleaned + deferred-cleaned so a crashed
// prior run cannot leave the next probe misreporting EEXIST as unsupported.

package ifacenetlink

import (
	"errors"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	macvlanProbeParent = "zedoc-mvl-p"
	macvlanProbeChild  = "zedoc-mvl-m"
)

func probeMacvlanCapability() macvlanProbeResult {
	cleanupProbeLink(macvlanProbeChild)
	cleanupProbeLink(macvlanProbeParent)
	defer cleanupProbeLink(macvlanProbeChild)
	defer cleanupProbeLink(macvlanProbeParent)

	dummy := &netlink.Dummy{Name: macvlanProbeParent}
	if err := netlink.LinkAdd(dummy); err != nil {
		if errors.Is(err, unix.EPERM) {
			return macvlanProbeNoPrivilege
		}
		// Cannot even create a dummy parent -- the probe cannot run, so it
		// cannot vouch for macvlan support.
		return macvlanProbeUnsupported
	}
	parent, err := netlink.LinkByName(macvlanProbeParent)
	if err != nil {
		return macvlanProbeUnsupported
	}
	mv := &netlink.Macvlan{
		Name:        macvlanProbeChild,
		ParentIndex: parent.Attrs().Index,
		Mode:        netlink.MACVLAN_MODE_BRIDGE,
	}
	if err := netlink.LinkAdd(mv); err != nil {
		if errors.Is(err, unix.EPERM) {
			return macvlanProbeNoPrivilege
		}
		return macvlanProbeUnsupported
	}
	return macvlanProbeOK
}

// probeCleanupPause and probeCleanupTries bound the wait for a change of an interface that
// runs at the moment of the cleanup: 2 seconds.
const (
	probeCleanupPause = 50 * time.Millisecond
	probeCleanupTries = 40
)

// cleanupProbeLink deletes a probe link by name. A missing link is no error. The deletion
// does not wait for a change of an interface in progress, so it is tried again: a probe link
// that stays is a device on the router that nobody asked for, until the next probe.
func cleanupProbeLink(name string) {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return
	}
	remove := func() error { return nativeVLANProbeDelete(link) }
	if delErr := tryWhilePending(remove, probeCleanupPause, probeCleanupTries); delErr != nil {
		logger().Warn("iface: cleanup macvlan probe link", "name", name, "err", delErr)
	}
}

// tryWhilePending runs remove until it answers something else than
// iface.ErrNativeAccessPending, at most tries times with pause between them, and answers the
// last answer.
func tryWhilePending(remove func() error, pause time.Duration, tries int) error {
	err := remove()
	for range tries - 1 {
		if !errors.Is(err, iface.ErrNativeAccessPending) {
			return err
		}
		time.Sleep(pause)
		err = remove()
	}
	return err
}
