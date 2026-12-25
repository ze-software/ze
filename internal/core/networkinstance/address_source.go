// Design: docs/architecture/cli/command-namespacing.md -- the addresses a feature gives an interface
// Related: interface_use.go -- InterfaceUse, the other direction: the interfaces and addresses a feature names

package networkinstance

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

// GivenAddress is one address that the config of a feature puts on an
// interface, beside the addresses of the interface itself.
type GivenAddress struct {
	Address netip.Addr
	// Interface is the name of the interface in the config, without a vlan-id.
	Interface string
	// Unit is the key of the unit that has the address.
	Unit string
	// Path is the config path that gives the address, as an operator types it.
	Path string
}

// AddressSource declares that a feature puts addresses on interfaces.
type AddressSource struct {
	// Feature names the feature, such as "VRRP".
	Feature string
	// Values lists the addresses root gives, in a fixed order. root is a whole
	// config in Tree.ToPluginMap form. Values MUST NOT change root and MUST be safe
	// for concurrent use. It answers what is written and judges nothing: this
	// package leaves out an address of a disabled interface or unit, and finds the
	// instance of the others.
	Values func(root map[string]any) []GivenAddress
}

// ErrInvalidAddressSource is returned for an AddressSource that is incomplete
// or whose feature is registered already.
var ErrInvalidAddressSource = errors.New("networkinstance: invalid address source")

var addressSources struct {
	sync.RWMutex
	registered []AddressSource
}

// RegisterAddressSource adds source to the sources AddressesOf reads. A feature
// MUST call it during init. A feature that is not in the build registers
// nothing, so no reader names a feature. Safe for concurrent use.
func RegisterAddressSource(source AddressSource) error {
	if source.Feature == "" {
		return fmt.Errorf("%w: it names no feature", ErrInvalidAddressSource)
	}
	if source.Values == nil {
		return fmt.Errorf("%w: %s has no Values", ErrInvalidAddressSource, source.Feature)
	}
	addressSources.Lock()
	defer addressSources.Unlock()
	for _, held := range addressSources.registered {
		if held.Feature == source.Feature {
			return fmt.Errorf("%w: %s is registered already", ErrInvalidAddressSource, source.Feature)
		}
	}
	addressSources.registered = append(addressSources.registered, source)
	slices.SortFunc(addressSources.registered, func(a, b AddressSource) int {
		return strings.Compare(a.Feature, b.Feature)
	})
	return nil
}

// AddressSources returns the registered sources, sorted by feature. The caller
// owns the result. Safe for concurrent use.
func AddressSources() []AddressSource {
	addressSources.RLock()
	defer addressSources.RUnlock()
	return slices.Clone(addressSources.registered)
}

// ReplaceAddressSourcesForTest makes sources the only registered ones and
// returns the function that puts the earlier ones back. Only a test calls it.
func ReplaceAddressSourcesForTest(sources ...AddressSource) (restore func()) {
	addressSources.Lock()
	defer addressSources.Unlock()
	saved := addressSources.registered
	addressSources.registered = slices.Clone(sources)
	return func() {
		addressSources.Lock()
		defer addressSources.Unlock()
		addressSources.registered = saved
	}
}
