// Design: docs/features/interfaces.md -- plugin-owned devices (macvlan)
// Related: config_apply.go -- reconcileOwnedDevices, the pass these steps belong to
// Related: device_owner.go -- the registry of macvlans
// Related: backend_switch.go -- takeBackend, which leaves a backend without them
// Related: backend.go -- ErrMacvlanUnsupported

package iface

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// makeOwnedMacvlan makes the registered macvlan desired, as one step of journal, which can be
// nil. made is false, with no error, when the device is left out: its parent is not there, or
// this backend makes no macvlan. A pass MUST NOT fail for either one, because a commit that has
// nothing to do with the device would be refused. The plugin that registered the device reports
// that it has none. When the parent appears, its event asks for the pass again.
func makeOwnedMacvlan(b Backend, journal *sdk.Journal, desired MacvlanSpec) (made bool, err error) {
	leftOut := ""
	err = applyBackendStep(b, journal, func() error {
		createErr := b.CreateMacvlanDevice(desired)
		if createErr == nil {
			return nil
		}
		if errors.Is(createErr, ErrMacvlanUnsupported) {
			leftOut = "the interface backend makes no macvlan"
			return nil
		}
		// The parent can go between the listing of the pass and this step.
		if _, readErr := b.GetLink(desired.Parent); errors.Is(readErr, ErrInterfaceNotFound) {
			leftOut = "its parent is not there"
			return nil
		}
		return createErr
	}, func() error {
		if leftOut != "" {
			return nil // Nothing was made.
		}
		return deleteIfThere(b, desired.Name)
	})
	if err != nil {
		return false, err
	}
	if leftOut != "" {
		logMacvlanLeftOut(desired, leftOut)
		return false, nil
	}
	return true, nil
}

// ownedOutcome is what one pass did to the registered macvlans that it did not find as they
// have to be.
type ownedOutcome struct {
	// leftOut names the macvlans that do not exist. No address can go on them.
	leftOut []string
	// remade names the macvlans that the pass deleted and made again. Their addresses went
	// with the old device, so the listing of before the pass is wrong for them.
	remade []string
}

// matchMacvlanMTU gives the macvlan cur the MTU of parent. Linux lowers a macvlan with its
// parent and does not raise it again. It is set in place, because a macvlan that is made again
// for it takes the sockets of its owner away. there is false when the macvlan went meanwhile.
func matchMacvlanMTU(b Backend, journal *sdk.Journal, cur, parent *InterfaceInfo) (there bool, err error) {
	if cur.MTU == parent.MTU {
		return true, nil
	}
	there = true
	err = applyBackendStep(b, journal, func() error {
		setErr := b.SetMTU(cur.Name, parent.MTU)
		if setErr == nil {
			return nil
		}
		if _, readErr := b.GetLink(cur.Name); errors.Is(readErr, ErrInterfaceNotFound) {
			there = false // It went with its parent after the listing.
			return nil
		}
		return setErr
	}, func() error {
		if !there {
			return nil
		}
		if _, readErr := b.GetLink(cur.Name); errors.Is(readErr, ErrInterfaceNotFound) {
			return nil // It went with its parent, so there is nothing to give back.
		}
		return restoreMTUs(b, []heldMTU{{name: cur.Name, mtu: cur.MTU, index: cur.Index}})
	})
	return there, err
}

// logMacvlanLeftOut says why the kernel has no device for a registration. It is no warning: the
// plugin that wants the device warns when it goes without one.
func logMacvlanLeftOut(desired MacvlanSpec, why string) {
	loggerPtr.Load().Info("iface owned-device: a macvlan waits, and its addresses with it",
		"name", desired.Name, "parent", desired.Parent, "why", why)
}

// deleteOrphanDevices deletes each device of infos that has the mark of an owner and that
// registered calls a device of an owned kind with no registration. Both facts are required, the
// kind and the mark, so an operator's device and a marked device of another kind are never
// touched. It answers false at the first failure, which record has then.
func deleteOrphanDevices(b Backend, journal *sdk.Journal, infos []InterfaceInfo,
	registered func(*InterfaceInfo) (isRegistered, ownedKind bool), record func(string, error)) bool {
	for i := range infos {
		info := &infos[i]
		if !strings.HasPrefix(info.Alias, ownedDeviceAliasPrefix) {
			continue
		}
		isRegistered, ownedKind := registered(info)
		if !ownedKind {
			continue
		}
		if isRegistered {
			continue
		}
		name := info.Name
		// refuse-by-default: guards applyConfigPass -- record captures the delete failure and false stops further owned-device cleanup
		if err := applyBackendStep(b, journal, func() error {
			return deleteIfThere(b, name)
		}, nil); err != nil {
			record("delete orphan owned "+info.Type, fmt.Errorf("%s: %w", name, err))
			return false
		}
		loggerPtr.Load().Info("iface owned-device: deleted orphan device", "name", name, "type", info.Type, "alias", info.Alias)
	}
	return true
}

// removeOwnedMacvlans deletes each macvlan of b that has the mark of an owner, and keeps the
// registrations. It goes by the mark, because the pass that deletes a macvlan whose registration
// was just dropped can still be to come. removed reports that one was deleted, also beside an
// error. The caller MUST hold reconcileMu, and MUST ask for a device pass when b stays. b can
// be nil.
func removeOwnedMacvlans(b Backend) (removed bool, err error) {
	if b == nil {
		return false, nil
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return false, fmt.Errorf("list the interfaces to delete the owned macvlans: %w", err)
	}
	for i := range infos {
		info := &infos[i]
		if info.Type != zeTypeMacvlan {
			continue
		}
		if !strings.HasPrefix(info.Alias, ownedDeviceAliasPrefix) {
			continue
		}
		if err := deleteIfThere(b, info.Name); err != nil {
			return removed, fmt.Errorf("delete the owned macvlan %s: %w", info.Name, err)
		}
		removed = true
		loggerPtr.Load().Info("iface owned-device: deleted a macvlan, because the interface backend changes", "name", info.Name)
	}
	return removed, nil
}
