// Design: docs/architecture/plugin/plugin-system.md -- apply-stage and routing-distance declarations
// Related: registry.go -- Registration fields and Register validation calling validateApplyOrderDecl

package registry

import (
	"errors"
	"fmt"
	"sync"
)

// ApplyStage classifies when a plugin's configuration is applied during boot
// and recovery relative to hub-owned management setup (AAA and SSH).
type ApplyStage uint8

const (
	// ApplyStageDefault applies during the normal post-management stage.
	ApplyStageDefault ApplyStage = 0
	// ApplyStageInterface applies in Stage 1 (interfaces and prerequisites),
	// strictly before Stage 2 hub-owned management (AAA and SSH) starts.
	ApplyStageInterface ApplyStage = 1
)

// RoutingDistanceKeyResolver resolves a plugin's rib/distance leaf key
// dynamically from the lowered config tree (for example, BGP selecting "ebgp"
// when any active eBGP peer is configured and "ibgp" otherwise).
type RoutingDistanceKeyResolver func(tree map[string]any) (string, error)

// RoutingDistanceDecl declares how a routing protocol plugin resolves its
// rib/distance leaf key for administrative-distance apply ordering.
//
// A plugin declares at most one of Key (static leaf name, e.g. "ospf") or
// ResolveKey (dynamic resolver reading the config tree). Setting both is
// refused at Register time.
type RoutingDistanceDecl struct {
	Key        string
	ResolveKey RoutingDistanceKeyResolver
}

// IsDeclared reports whether this plugin participates in distance-ordered
// routing apply sequencing.
func (d RoutingDistanceDecl) IsDeclared() bool {
	return d.Key != "" || d.ResolveKey != nil
}

const routingDistanceKeyMaxLen = 64

var (
	// ErrInvalidApplyStage is returned when Registration.ApplyStage carries an
	// unknown stage value.
	ErrInvalidApplyStage = errors.New("registry: invalid apply stage")
	// ErrInvalidRoutingDistance is returned when Registration.RoutingDistance
	// sets both Key and ResolveKey or supplies an invalid Key syntax.
	ErrInvalidRoutingDistance = errors.New("registry: invalid routing distance declaration")
)

// ValidRoutingDistanceKey reports whether key matches the YANG leaf-name
// pattern `[a-z][a-z0-9-]*` with length 1..64.
func ValidRoutingDistanceKey(key string) bool {
	if key == "" {
		return false
	}
	if len(key) > routingDistanceKeyMaxLen {
		return false
	}
	first := key[0]
	if first < 'a' {
		return false
	}
	if first > 'z' {
		return false
	}
	for i := 1; i < len(key); i++ {
		c := key[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '-' {
			return false
		}
	}
	return true
}

func validateApplyOrderDecl(reg *Registration) error {
	switch reg.ApplyStage {
	case ApplyStageDefault, ApplyStageInterface:
	default:
		return fmt.Errorf("%w: plugin %q has unknown apply stage %d", ErrInvalidApplyStage, reg.Name, reg.ApplyStage)
	}
	if reg.RoutingDistance.Key != "" && reg.RoutingDistance.ResolveKey != nil {
		return fmt.Errorf("%w: plugin %q cannot set both Key (%q) and ResolveKey",
			ErrInvalidRoutingDistance, reg.Name, reg.RoutingDistance.Key)
	}
	if reg.RoutingDistance.Key != "" && !ValidRoutingDistanceKey(reg.RoutingDistance.Key) {
		return fmt.Errorf("%w: plugin %q routing distance key %q must match [a-z][a-z0-9-]* (1..64 bytes)",
			ErrInvalidRoutingDistance, reg.Name, reg.RoutingDistance.Key)
	}
	return nil
}

var (
	routingDistanceResolversMu sync.RWMutex
	routingDistanceResolvers   = make(map[string]RoutingDistanceKeyResolver)
)

// RegisterRoutingDistanceResolver registers a dynamic rib/distance key resolver
// for pluginName from an init() package that cannot be imported by the plugin's
// own register.go without an import cycle (matching RegisterReactorFactory).
// MUST be called from init() only; after Seal it panics and installs nothing.
func RegisterRoutingDistanceResolver(pluginName string, fn RoutingDistanceKeyResolver) {
	if pluginName == "" {
		panic("BUG: registry: RegisterRoutingDistanceResolver called with empty plugin name")
	}
	if fn == nil {
		panic("BUG: registry: RegisterRoutingDistanceResolver called with nil resolver for " + pluginName)
	}
	mu.RLock()
	defer mu.RUnlock()
	panicIfSealedLocked("RegisterRoutingDistanceResolver", "routing distance resolver", pluginName)
	routingDistanceResolversMu.Lock()
	defer routingDistanceResolversMu.Unlock()
	routingDistanceResolvers[pluginName] = fn
}

// GetRoutingDistanceResolver returns the registered dynamic rib/distance key
// resolver for pluginName, or nil if none was registered.
func GetRoutingDistanceResolver(pluginName string) RoutingDistanceKeyResolver {
	routingDistanceResolversMu.RLock()
	defer routingDistanceResolversMu.RUnlock()
	return routingDistanceResolvers[pluginName]
}
