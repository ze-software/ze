// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- non-Linux dataplane stub

//go:build !linux

package dataplane

import (
	"fmt"
	"net"
	"runtime"
)

type xfrmBackend struct{}

func newXFRMBackend() (Dataplane, error) {
	return &xfrmBackend{}, nil
}

// RequiresForwardPolicy preserves XFRM's policy model; installation remains unsupported.
func (b *xfrmBackend) RequiresForwardPolicy() bool { return true }

// RequiresPolicyInterface is false: XFRM uses a node-wide SPD model.
func (b *xfrmBackend) RequiresPolicyInterface() bool { return false }

// SetPolicyInterface is a documented no-op on the XFRM stub: XFRM uses a
// node-wide SPD model with no per-interface SPD bind.
func (b *xfrmBackend) SetPolicyInterface(_ string) error { return nil }

// GathersForwardFragments has no kernel to ask on this platform, so it answers that it
// cannot tell rather than that the kernel does not gather.
func (b *xfrmBackend) GathersForwardFragments() (bool, error) {
	return false, fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

func (b *xfrmBackend) InstallSA(_ SAParams) error {
	return fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

func (b *xfrmBackend) RemoveSA(_ uint32, _ net.IP, _ uint8) error {
	return fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

// CatchAllSupported refuses: no XFRM exists off Linux, so no entry of any kind can be
// installed.
func (b *xfrmBackend) CatchAllSupported() error {
	return fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

// SAOptionsSupported judges no option: off Linux InstallSA answers ErrNotSupported for
// every SA, so the engine keeps each Child SA degraded whatever its options carry, and
// a refusal here would refuse every peer for a reason the install never reaches.
func (b *xfrmBackend) SAOptionsSupported(_ SAOptions) error {
	return nil
}

// SACountersSupported judges no counter path: off Linux InstallSA answers
// ErrNotSupported for every SA, so the engine keeps each Child SA degraded whatever
// its lifetime carries, and a refusal here would refuse configs on non-Linux hosts
// where no dataplane runs.
func (b *xfrmBackend) SACountersSupported() error {
	return nil
}

func (b *xfrmBackend) InstallPolicy(_ SPParams) error {
	return fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

func (b *xfrmBackend) RemovePolicy(_, _ *net.IPNet, _ SADir) error {
	return fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

func (b *xfrmBackend) RemovePolicyParams(_ SPParams) error {
	return fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

func (b *xfrmBackend) ListSAs(_ uint32) ([]SAInfo, error) {
	return nil, fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

func (b *xfrmBackend) ListPolicies() ([]PolicyInfo, error) {
	return nil, fmt.Errorf("%w: xfrm not available on %s", ErrNotSupported, runtime.GOOS)
}

func (b *xfrmBackend) Close() error { return nil }
