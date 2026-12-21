// Design: docs/features/interfaces.md -- Bond interface management
// Overview: ifacenetlink.go -- package hub

//go:build linux

package ifacenetlink

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/iface"
)

func (b *netlinkBackend) CreateBond(spec iface.BondSpec) error {
	return fmt.Errorf("bond %q: %w", spec.Name, iface.ErrBondNotSupported)
}

func (b *netlinkBackend) UpdateBond(spec iface.BondSpec) error {
	return fmt.Errorf("bond %q: %w", spec.Name, iface.ErrBondNotSupported)
}

func (b *netlinkBackend) BondAddMember(bondName, portName string, _ iface.BondSpec) error {
	return fmt.Errorf("bond %q member %q: %w", bondName, portName, iface.ErrBondNotSupported)
}

func (b *netlinkBackend) BondDelMember(portName string) error {
	return fmt.Errorf("bond member %q: %w", portName, iface.ErrBondNotSupported)
}
