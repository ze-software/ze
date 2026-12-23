// Design: docs/architecture/iface/management.md -- restoring configured IPv6 addresses.

package iface

import (
	"errors"
	"net/netip"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/report"
)

// restoreStaticIPv6 uses the rate sample to find missing addresses without
// another dump on a healthy router. Only static addresses in config are
// eligible. A member of a named network instance that is not in it gets none:
// they would be addresses of the default instance. The caller MUST exclude
// config apply and rollback.
func restoreStaticIPv6(cfg *ifaceConfig, b Backend, ifs []InterfaceInfo) {
	if cfg == nil {
		return
	}
	if cfg.Backend != "kernel" {
		return
	}
	devices := cfg.bindDevices(ifs)
	stray := cfg.strayMembers(ifs)
	byName := make(map[string]*InterfaceInfo, len(ifs))
	for i := range ifs {
		byName[ifs[i].Name] = &ifs[i]
	}
	forEachEnabledUnit(cfg, func(name string, u *unitEntry) {
		if u.IPv6 == nil {
			return
		}
		if len(u.IPv6.Addresses) == 0 {
			return
		}
		device, bound := deviceFor(devices, name)
		if !bound {
			return
		}
		sample := byName[unitOSName(device, u)]
		if !canRestoreIPv6(sample) {
			return
		}
		if stray[sample.Name] {
			return
		}
		var missing []netip.Prefix
		for _, cidr := range u.IPv6.Addresses {
			prefix, err := netip.ParsePrefix(cidr)
			if err == nil && prefix.Addr().Is6() && !hasIPv6Prefix(sample, prefix) {
				missing = append(missing, prefix)
			}
		}
		if len(missing) == 0 {
			return
		}
		parent := byName[device]
		if parent == nil {
			return
		}
		if !cfg.matchesStaticIPv6Device(name, parent.Type) {
			return
		}
		if u.VLANID > 0 && (sample.VlanID != u.VLANID || sample.ParentIndex != parent.Index) {
			return
		}
		restoreIPv6Prefixes(b, sample, missing)
	})
}

// matchesStaticIPv6Device applies the configured kind check before restoring
// addresses to a device Ze creates. Ethernet entries already use bindDevices.
func (cfg *ifaceConfig) matchesStaticIPv6Device(name, liveKind string) bool {
	kind := cfg.ifaceType(name)
	switch kind {
	case "":
		return true
	case zeTypeTunnel:
		for i := range cfg.Tunnel {
			if cfg.Tunnel[i].Name == name {
				kind, known := cfg.Tunnel[i].Spec.Kind.kernelLinkType()
				return known && kind == liveKind
			}
		}
		return false
	case zeTypeCrossConnect:
		return liveKind == TypeVeth // The kernel calls a port a veth.
	default:
		return kind == liveKind
	}
}

func canRestoreIPv6(info *InterfaceInfo) bool {
	return info != nil && info.AdminState == AdminStateUp && info.AddressesRead
}

func hasIPv6Prefix(info *InterfaceInfo, prefix netip.Prefix) bool {
	address := prefix.Addr().String()
	for _, current := range info.Addresses {
		if current.PrefixLength == prefix.Bits() && current.Address == address {
			return true
		}
	}
	return false
}

func restoreIPv6Prefixes(b Backend, sample *InterfaceInfo, missing []netip.Prefix) {
	// A sample may predate another flap or a completed apply. Recheck the
	// exact device before writing, and serialize the write with the other
	// address reconcilers.
	if !reconcileMu.TryLock() {
		return
	}
	defer reconcileMu.Unlock()
	live, err := b.GetInterface(sample.Name)
	if errors.Is(err, ErrInterfaceNotFound) {
		return
	}
	if err != nil {
		for _, prefix := range missing {
			reportIPv6RestoreFailure(sample.Name, prefix, err)
		}
		return
	}
	if !canRestoreIPv6(live) {
		return
	}
	if live.Index != sample.Index {
		return
	}
	if live.CounterGeneration != sample.CounterGeneration {
		return
	}
	if live.Type != sample.Type {
		return
	}
	if live.ParentIndex != sample.ParentIndex {
		return
	}
	// It joined or left a network instance since the sample.
	if live.MasterIndex != sample.MasterIndex {
		return
	}
	if live.VlanID != sample.VlanID {
		return
	}
	leased := leasedAddressSet()[live.Name]
	for _, prefix := range missing {
		cidr := prefix.String()
		if leased[cidr] {
			continue
		}
		if hasIPv6Prefix(live, prefix) {
			continue
		}
		if err := b.AddAddress(live.Name, cidr); err != nil && !errors.Is(err, syscall.EEXIST) {
			reportIPv6RestoreFailure(live.Name, prefix, err)
		}
	}
}

func reportIPv6RestoreFailure(name string, prefix netip.Prefix, err error) {
	cidr := prefix.String()
	fix := "ze show interface | limit name " + name + " | extensive"
	message := "Could not restore configured IPv6 address " + cidr + " on " + name + ": " + err.Error()
	if report.RaiseErrorFixOnce(reportSourceIface, codeDoctorIfaceAddressAdd, name+" "+cidr, report.FitMessage(message), fix, time.Minute) {
		loggerPtr.Load().Warn("interface: a configured IPv6 address is missing and could not be restored",
			"iface", name, "addr", cidr, "err", err, "fix", fix, "code", codeDoctorIfaceAddressAdd)
	}
}
