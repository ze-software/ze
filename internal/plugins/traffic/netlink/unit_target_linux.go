// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- unit-bound subscriber traffic control
// Related: backend_linux.go -- Apply and RestoreOriginal
// Related: rename_linux.go -- followRenames

//go:build linux

package trafficnetlink

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var _ traffic.UnitTargetBackend = (*backend)(nil)

func unitHolderKey(ifIndex uint32) string {
	var buf textbuf.Buffer
	return buf.Str("unit:").Uint(uint64(ifIndex)).String()
}

func unitTargetLabel(target traffic.UnitTarget) string {
	if target.Name != "" {
		return target.Name
	}
	var buf textbuf.Buffer
	return buf.Str("ifindex ").Uint(uint64(target.IfIndex)).String()
}

func validateUnitTarget(target traffic.UnitTarget) error {
	if target.IfIndex == 0 {
		return errors.New("trafficnetlink: subscriber PPP unit target requires a non-zero interface index")
	}
	if uint64(target.IfIndex) > math.MaxInt32 {
		return errors.New("trafficnetlink: subscriber PPP unit target interface index exceeds int32 range")
	}
	return nil
}

// ApplyToUnit programs traffic control on the exact kernel PPP unit identified
// by target.IfIndex, refusing non-PPP links and deleted units even when
// target.Name has been reused by another device.
func (b *backend) ApplyToUnit(ctx context.Context, target traffic.UnitTarget, qos traffic.InterfaceQoS) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateUnitTarget(target); err != nil {
		return err
	}
	label := unitTargetLabel(target)
	qosForLink := qos
	qosForLink.Interface = label
	if err := verifyDesired(map[string]traffic.InterfaceQoS{label: qosForLink}); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errBackendClosed
	}

	index := int(target.IfIndex)
	link, err := b.ops.linkByIndex(index)
	if _, gone := errors.AsType[netlink.LinkNotFoundError](err); gone {
		return &traffic.MissingInterfaceError{
			Interface: label,
			Cause:     fmt.Errorf("trafficnetlink: ppp unit ifindex %d (%q): %w", target.IfIndex, label, err),
		}
	}
	if err != nil {
		return fmt.Errorf("trafficnetlink: ppp unit ifindex %d (%q): %w", target.IfIndex, label, err)
	}
	if link.Type() != "ppp" {
		return fmt.Errorf("trafficnetlink: ifindex %d resolved to %q (%s), not a ppp unit", target.IfIndex, link.Attrs().Name, link.Type())
	}

	if err := b.ensureSnapshot(link, qosForLink.Ingress.Set(), qosForLink.Egress.Set(), qosForLink.Qdisc.Type != 0); err != nil {
		if refused, ok := errors.AsType[*traffic.RefusedInterfaceError](err); ok {
			return &traffic.RefusedInterfaceError{
				Interface: label,
				Fix:       refused.Fix,
				Cause:     fmt.Errorf("trafficnetlink: interface %q: %w", label, refused.Cause),
			}
		}
		return fmt.Errorf("trafficnetlink: interface %q: snapshot original qdisc: %w", label, err)
	}

	osName := link.Attrs().Name
	b.holders[osName] = unitHolderKey(target.IfIndex)
	qosForLink.Interface = osName
	if err := b.applyInterface(link, &qosForLink); err != nil {
		return fmt.Errorf("interface %q: %w", label, err)
	}
	return nil
}

// RestoreOriginalUnit restores and drops the pre-Ze qdisc snapshot of the
// original kernel PPP unit identified by target.IfIndex, following renames and
// leaving any replacement device at target.Name untouched.
func (b *backend) RestoreOriginalUnit(ctx context.Context, target traffic.UnitTarget) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateUnitTarget(target); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errBackendClosed
	}

	index := int(target.IfIndex)
	snapKey, snap, hasSnap := b.snapshotByIfIndexLocked(index)
	// refuse-by-default: guards writeOriginal -- no snapshot was captured for this unit index, so there is no pre-Ze state for writeOriginal to restore
	if !hasSnap {
		b.clearUnitHolderLocked(target.IfIndex)
		return nil
	}
	if b.snapshotReadyErr != nil {
		return b.stillShaped(snapKey, b.snapshotReadyErr)
	}

	link, err := b.ops.linkByIndex(index)
	if _, gone := errors.AsType[netlink.LinkNotFoundError](err); gone {
		if cur, ok := b.snapshots[snapKey]; ok && cur.IfIndex == index {
			if err := b.forgetDevice(snapKey); err != nil {
				return err
			}
		}
		b.clearUnitHolderLocked(target.IfIndex)
		return nil
	}
	if err != nil {
		return b.stillShaped(snapKey, fmt.Errorf("lookup ppp unit ifindex %d: %w", index, err))
	}
	if link.Type() != "ppp" {
		if cur, ok := b.snapshots[snapKey]; ok && cur.IfIndex == index {
			if err := b.forgetDevice(snapKey); err != nil {
				return err
			}
		}
		b.clearUnitHolderLocked(target.IfIndex)
		return nil
	}
	if link.Attrs().Name != snapKey {
		if _, err := b.followRenames(); err != nil {
			return b.stillShaped(snapKey, err)
		}
		snapKey, snap, hasSnap = b.snapshotByIfIndexLocked(index)
		// refuse-by-default: guards writeOriginal -- followRenames found the unit snapshot already released, so there is no pre-Ze state for writeOriginal to restore
		if !hasSnap {
			b.clearUnitHolderLocked(target.IfIndex)
			return nil
		}
	}

	identity, err := b.identifyLink(link, snap)
	if err != nil {
		return b.stillShaped(snapKey, err)
	}
	if identity == linkOther {
		if cur, ok := b.snapshots[snapKey]; ok && cur.IfIndex == index {
			if err := b.forgetDevice(snapKey); err != nil {
				return err
			}
		}
		b.clearUnitHolderLocked(target.IfIndex)
		return nil
	}
	if err := b.writeOriginal(link, snap); err != nil {
		return err
	}
	return b.forgetDevice(snapKey)
}

func (b *backend) snapshotByIfIndexLocked(ifIndex int) (string, tcInterfaceSnapshot, bool) {
	for name, snap := range b.snapshots {
		if snap.BootID == b.bootID && snap.IfIndex == ifIndex {
			return name, snap, true
		}
	}
	return "", tcInterfaceSnapshot{}, false
}

func (b *backend) clearUnitHolderLocked(ifIndex uint32) {
	want := unitHolderKey(ifIndex)
	for dev, holder := range b.holders {
		if holder == want {
			delete(b.holders, dev)
		}
	}
}
