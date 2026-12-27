// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- dataplane backend registry
//
// The noop backend accepts every install/remove and reports no state. Test
// infrastructure only: unprivileged control-plane .ci tests select it via
// ze.test.ike.dataplane=noop (internal/component/ike/engine/testport.go) so
// two local daemons can complete IKEv2 negotiation without CAP_NET_ADMIN.
// Production selects "kernel" by default (or "vpp" on ze_vpp builds), where an
// EPERM install stays fatal by design (a daemon that negotiates SAs but cannot
// program the kernel would silently blackhole traffic -- see engine/child.go
// isXFRMUnsupported).
// Registered in register.go alongside kernel (and vpp in register_vpp.go).

package dataplane

import (
	"fmt"
	"net"
)

func newNoopBackend() (Dataplane, error) { return noopDataplane{}, nil }

type noopDataplane struct{}

// RequiresForwardPolicy selects the generic in/out model for this control-plane fixture.
func (noopDataplane) RequiresForwardPolicy() bool { return false }

// RequiresPolicyInterface is false: this test-only no-op backend binds no SPD.
func (noopDataplane) RequiresPolicyInterface() bool { return false }

// SetPolicyInterface is a documented no-op on the test-only no-op backend.
func (noopDataplane) SetPolicyInterface(string) error { return nil }

func (noopDataplane) InstallSA(SAParams) error                         { return nil }
func (noopDataplane) RemoveSA(uint32, net.IP, uint8) error             { return nil }
func (noopDataplane) InstallPolicy(SPParams) error                     { return nil }
func (noopDataplane) RemovePolicy(*net.IPNet, *net.IPNet, SADir) error { return nil }
func (noopDataplane) RemovePolicyParams(SPParams) error                { return nil }
func (noopDataplane) Close() error                                     { return nil }

// CatchAllSupported answers yes, as every other install of this test-only backend does.
func (noopDataplane) CatchAllSupported() error { return nil }

// GathersForwardFragments answers no: this backend carries no packet, so it reassembles
// none. It has no forward lookup either (RequiresForwardPolicy), so the engine never
// projects an entry onto one.
func (noopDataplane) GathersForwardFragments() (bool, error) { return false, nil }

// SAOptionsSupported answers yes, as every other install of this test-only backend
// does: it carries no packet, so no option is left unapplied.
func (noopDataplane) SAOptionsSupported(SAOptions) error { return nil }

// SACountersSupported answers yes, as every other capability of this test-only
// backend does, so unprivileged control-plane fixtures can commit volume lifetimes.
func (noopDataplane) SACountersSupported() error { return nil }

// AttachOverrideGuard and DetachOverrideGuard accept, as every other write of this
// test-only backend does.
func (noopDataplane) AttachOverrideGuard() error { return nil }
func (noopDataplane) DetachOverrideGuard() error { return nil }

// OverrideGuardState refuses, as ListPolicies does: this backend attached nothing,
// so an answer would be a claim about the machine it cannot make.
func (noopDataplane) OverrideGuardState() (OverrideGuardState, error) {
	return OverrideGuardState{}, fmt.Errorf("%w: the noop dataplane attaches nothing, so it cannot read the override guard", ErrNotSupported)
}

// ListSAs and ListPolicies REFUSE rather than report an empty dataplane.
//
// The write methods above succeed so an unprivileged .ci can complete an IKEv2
// negotiation. The read methods cannot follow them: this backend installs
// nothing, so "no SAs" is true of its own state and false about the machine, and
// an operator who reaches these commands is asking about the machine. Answering
// a question you cannot answer with a confident empty table is the fail-open
// shape ai/rules/evidence.md bans.
func (noopDataplane) ListSAs(uint32) ([]SAInfo, error) {
	return nil, fmt.Errorf("%w: the noop dataplane installs nothing, so it cannot enumerate the SAD", ErrNotSupported)
}

func (noopDataplane) ListPolicies() ([]PolicyInfo, error) {
	return nil, fmt.Errorf("%w: the noop dataplane installs nothing, so it cannot enumerate the SPD", ErrNotSupported)
}
