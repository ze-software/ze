// Design: docs/architecture/irr-owner.md -- consumer registration for IRR and PeeringDB needs
// Related: internal/plugins/irr/register.go -- checks registered consumers against system irr
// Related: internal/component/config/system/register.go -- checks registered consumers against system peeringdb

package irr

import (
	"cmp"
	"errors"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
)

// Need describes one active configuration reference that requires an IRR whois
// server and, when PeeringDB is true, a PeeringDB API endpoint.
type Need struct {
	// Where describes the referencing filter in operator terms
	// (for example, "bgp peer isp1 names AS-EXAMPLE" or "firewall table wan names AS-EXAMPLE").
	Where string
	// PeeringDB is true when the reference names a bare AS number without an
	// explicit AS-SET and therefore requires PeeringDB AS-SET discovery.
	PeeringDB bool
}

// ConsumerNeedFunc inspects a parsed configuration tree and returns every
// active reference that requires IRR (and optionally PeeringDB).
// Implementations MUST NOT modify tree and MUST be safe for concurrent use.
type ConsumerNeedFunc func(tree *config.Tree) []Need

type registeredConsumer struct {
	name string
	fn   ConsumerNeedFunc
}

var consumerRegistry struct {
	sync.RWMutex
	entries []registeredConsumer
}

// RegisterConsumer registers a consumer's IRR/PeeringDB need detector.
// Callers MUST register during init. Safe for concurrent use.
func RegisterConsumer(name string, fn ConsumerNeedFunc) error {
	if name == "" {
		return errors.New("irr: consumer registration requires a name")
	}
	if fn == nil {
		return errors.New("irr: consumer registration requires a detector function")
	}
	consumerRegistry.Lock()
	defer consumerRegistry.Unlock()
	for _, entry := range consumerRegistry.entries {
		if entry.name == name {
			return errors.New("irr: consumer " + name + " is already registered")
		}
	}
	consumerRegistry.entries = append(consumerRegistry.entries, registeredConsumer{name: name, fn: fn})
	slices.SortFunc(consumerRegistry.entries, func(a, b registeredConsumer) int {
		return cmp.Compare(a.name, b.name)
	})
	return nil
}

// NeededBy returns every IRR and PeeringDB need reported by registered
// consumers for tree, ordered deterministically by consumer name.
// Safe for concurrent use.
func NeededBy(tree *config.Tree) []Need {
	if tree == nil {
		return nil
	}
	consumerRegistry.RLock()
	entries := slices.Clone(consumerRegistry.entries)
	consumerRegistry.RUnlock()
	var needs []Need
	for _, entry := range entries {
		needs = append(needs, entry.fn(tree)...)
	}
	return needs
}
