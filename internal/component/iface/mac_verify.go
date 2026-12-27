// Design: docs/architecture/iface/management.md -- live commit-verify MAC change capability seam
// Related: adopted.go -- readHeldFrom, which invokes verifyMACChanges
// Related: backend.go -- optional MACChangeVerifier capability interface
// Related: kind_registry.go -- registeredKinds iterated so no interface kind is hardcoded

package iface

import "github.com/ze-software/ze/internal/core/textbuf"

// verifyMACChanges asks an optional MACChangeVerifier backend whether each
// active configured MAC address change is supported by the live interface
// before apply mutates any dataplane state. Backends without MACChangeVerifier
// skip this check and proceed to apply unchanged.
//
// Unchanged MACs, disabled entries, unbound selectors, absent devices, and
// bond members (whose MAC comes from the bond) are skipped to match
// applyConfigPass.
func (cfg *ifaceConfig) verifyMACChanges(infos []InterfaceInfo, b Backend) error {
	verifier, ok := b.(MACChangeVerifier)
	// refuse-by-default: guards readHeldFrom -- backends without MACChangeVerifier proceed to apply unchanged
	if !ok {
		return nil
	}
	devices := cfg.bindDevices(infos)
	bondMembers := bondMemberDevices(cfg, newInterfaceTargets(cfg, devices))
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.Entries == nil {
			continue
		}
		for _, e := range kind.Entries(cfg) {
			if e.Disable {
				continue
			}
			if e.MACAddress == "" {
				continue
			}
			device, bound := deviceFor(devices, e.Name)
			if !bound {
				continue
			}
			if bondMembers[device] {
				continue
			}
			held, exists := cfg.held[device]
			if !exists {
				continue
			}
			if sameMAC(held.mac, e.MACAddress) {
				continue
			}
			if err := verifier.VerifyMACChange(device, e.MACAddress, cfg.macConfigPath(kind.Name, e.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// macConfigPath builds the CLI configuration path prefix for entryName of
// kindName so VerifyMACChange refusals name the exact runnable delete command.
// L2 tunnels carry their mac container under encapsulation <tunnel-kind>.
func (cfg *ifaceConfig) macConfigPath(kindName, entryName string) string {
	var tb textbuf.Buffer
	tb.Reset().Str("interface ").Str(kindName).Byte(' ').Str(entryName)
	if kindName == zeTypeTunnel {
		for i := range cfg.Tunnel {
			if cfg.Tunnel[i].Name != entryName {
				continue
			}
			if cfg.Tunnel[i].Spec.Kind != TunnelKindUnknown {
				tb.Str(" encapsulation ").Str(cfg.Tunnel[i].Spec.Kind.String())
			}
			break
		}
	}
	return tb.String()
}
