// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- a renamed device keeps its snapshot
// Related: backend_linux.go -- ensureSnapshot and restoreOriginalLocked, which ask here before they give a snapshot up
// Related: snapshot_linux.go -- tcInterfaceSnapshot and compareLink

//go:build linux

package trafficnetlink

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/traffic"
)

// renameSeen reports whether the snapshots show that a device was renamed, for a
// link that is not the device of the snapshot under its name. Either that
// snapshot is of a device that can live on under another name, or another
// snapshot of this boot has the index of link. Within one boot the kernel gives
// an index to one device alone. The caller MUST hold b.mu.
func (b *backend) renameSeen(link netlink.Link) bool {
	attrs := link.Attrs()
	if _, replaced := b.snapshots[attrs.Name]; replaced {
		return true
	}
	for _, snap := range b.snapshots {
		if snap.BootID == b.bootID && snap.IfIndex == attrs.Index {
			return true
		}
	}
	return false
}

// followRenames moves what the backend remembers of each renamed device to its
// new name, on disk too, and answers the new name of each by its old one. It
// moves all of them at once, because two devices can exchange their names. A
// device whose name another one took, and that has no name now, is gone: what was
// remembered of it is dropped. The caller MUST hold b.mu.
func (b *backend) followRenames() (map[string]string, error) {
	links, err := b.ops.linkList()
	if err != nil {
		return nil, fmt.Errorf("list the devices to find a renamed one: %w", err)
	}
	byIndex := make(map[int]netlink.Link, len(links))
	for _, link := range links {
		byIndex[link.Attrs().Index] = link
	}
	moved := map[string]string{}
	snapshots := maps.Clone(b.snapshots)
	for old, snap := range b.snapshots {
		link, live := byIndex[snap.IfIndex]
		if !live {
			continue
		}
		now := link.Attrs().Name
		if now == old {
			continue
		}
		snap.Interface = now
		identity, err := b.identifyLink(link, snap)
		if err != nil {
			return nil, err
		}
		if identity == linkOther {
			continue
		}
		moved[old] = now
		snapshots[old] = snap
	}
	if len(moved) == 0 {
		return moved, nil
	}
	rekey(snapshots, moved)
	if err := saveTCSnapshots(snapshots); err != nil {
		return nil, err
	}
	b.snapshots = snapshots
	rekey(b.classNames, moved)
	rekey(b.defaultClasses, moved)
	rekey(b.holders, moved)
	return moved, nil
}

// rekey moves the value of each old name of moved to its new name, and drops the
// value the new name had, unless that one moves too.
func rekey[V any](values map[string]V, moved map[string]string) {
	kept := make(map[string]V, len(moved))
	for old, now := range moved {
		if value, ok := values[old]; ok {
			kept[now] = value
		}
	}
	for old, now := range moved {
		delete(values, old)
		delete(values, now)
	}
	maps.Copy(values, kept)
}

// releaseDevices releases each device that pick answers. The release of one can
// find that others were renamed, so with more than one the renames are followed
// first. A failure of that counts only when a device is left: each release looks for
// a renamed device again. The caller MUST hold b.mu.
func (b *backend) releaseDevices(pick func() []string) error {
	var errs []error
	var renameErr error
	devices := pick()
	if len(devices) > 1 {
		_, renameErr = b.followRenames()
		devices = pick()
	}
	for _, device := range devices {
		if err := b.restoreOriginalLocked(device); err != nil {
			errs = append(errs, err)
		}
	}
	// A release that moved the renamed devices can leave one under a name that
	// devices does not hold.
	if len(errs) > 0 || len(pick()) > 0 {
		errs = append(errs, renameErr)
	}
	return errors.Join(errs...)
}

// stillShaped is the error of a device that could not be given its original qdisc
// back. Its fix also removes Ze's ingress and egress policers while the snapshot
// of device says that they are there. The caller MUST hold b.mu.
func (b *backend) stillShaped(device string, cause error) error {
	snap := b.snapshots[device]
	var parts []string
	if snap.Policer {
		parts = append(parts, deletePolicerFix(device))
	}
	if snap.EgressPolicer {
		parts = append(parts, deleteEgressPolicerFix(device))
	}
	if snap.hasRootSnapshot() {
		parts = append(parts, deleteRootFix(device))
	}
	fix := deleteRootFix(device)
	if len(parts) > 0 {
		fix = strings.Join(parts, "; ")
	}
	return &traffic.ShapedInterfaceError{Device: device, Fix: fix, Cause: fmt.Errorf("trafficnetlink: interface %q: %w", device, cause)}
}

// stillPolicedSnapshot formats the fix naming whichever Ze policers snap recorded.
func stillPolicedSnapshot(device string, snap tcInterfaceSnapshot, cause error) error {
	var parts []string
	if snap.Policer {
		parts = append(parts, deletePolicerFix(device))
	}
	if snap.EgressPolicer {
		parts = append(parts, deleteEgressPolicerFix(device))
	}
	fix := deletePolicerFix(device)
	if len(parts) > 0 {
		fix = strings.Join(parts, "; ")
	}
	return &traffic.ShapedInterfaceError{Device: device, Fix: fix, Cause: fmt.Errorf("trafficnetlink: interface %q: %w", device, cause)}
}
