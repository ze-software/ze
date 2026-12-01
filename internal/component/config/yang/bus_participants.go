// Design: docs/architecture/config/yang-config-design.md — synthesized bus participant schema augmentation

// Related: compiled_participants.go -- participant targets consumed by the linked graph.

package yang

import (
	"slices"
	"strings"
	"sync"
)

const (
	busParticipantsModuleName = "ze-bus-participants"
	busPluginConfModuleName   = "ze-plugin-conf"
	busExtensionsModuleName   = "ze-extensions"
	busContainerName          = "bus"
	confModuleSuffix          = "-conf"
)

var (
	busTargetsMu       sync.RWMutex
	busStaticTargets   = map[string]struct{}{}
	busTargetsProvider func() []string
)

// RegisterBusParticipantTarget registers a schema path (for example
// "/alpha/item") to be augmented with a `container bus` carrying
// `uses plug:participant-bus`. Safe for concurrent use.
func RegisterBusParticipantTarget(path string) {
	normalized := NormalizeBusParticipantTarget(path)
	if normalized == "" {
		return
	}
	busTargetsMu.Lock()
	busStaticTargets[normalized] = struct{}{}
	busTargetsMu.Unlock()
}

// SetBusParticipantTargetsProvider installs a dynamic provider supplying
// additional participant schema paths (for example from registered compiled-in
// or external plugin declarations). Passing nil clears the provider. Safe for
// concurrent use.
func SetBusParticipantTargetsProvider(fn func() []string) {
	busTargetsMu.Lock()
	busTargetsProvider = fn
	busTargetsMu.Unlock()
}

// BusParticipantTargets answers the sorted, deduplicated union of statically
// registered and dynamically provided participant schema paths. Safe for
// concurrent use.
func BusParticipantTargets() []string {
	return busParticipantTargetsIncluding(nil)
}

// busParticipantTargetsIncluding retains the normalized paths from an already
// linked base while capturing the registrations available for a new join.
func busParticipantTargetsIncluding(held []string) []string {
	busTargetsMu.RLock()
	seen := make(map[string]struct{}, len(busStaticTargets)+len(held))
	for target := range busStaticTargets {
		seen[target] = struct{}{}
	}
	provider := busTargetsProvider
	busTargetsMu.RUnlock()

	for _, target := range held {
		seen[target] = struct{}{}
	}
	if provider != nil {
		for _, raw := range provider() {
			normalized := NormalizeBusParticipantTarget(raw)
			if normalized != "" {
				seen[normalized] = struct{}{}
			}
		}
	}

	if len(seen) == 0 {
		return nil
	}
	targets := make([]string, 0, len(seen))
	for target := range seen {
		targets = append(targets, target)
	}
	slices.Sort(targets)
	return targets
}

// ResetBusParticipantTargetsForTest clears the static target set and provider
// for the duration of a test and returns a restore function.
// MUST be paired with the returned restore, typically through t.Cleanup. Not
// safe for concurrent use with other tests that mutate targets.
func ResetBusParticipantTargetsForTest() (restore func()) {
	busTargetsMu.Lock()
	savedTargets := make(map[string]struct{}, len(busStaticTargets))
	for target := range busStaticTargets {
		savedTargets[target] = struct{}{}
	}
	savedProvider := busTargetsProvider
	busStaticTargets = map[string]struct{}{}
	busTargetsProvider = nil
	busTargetsMu.Unlock()

	return func() {
		busTargetsMu.Lock()
		busStaticTargets = savedTargets
		busTargetsProvider = savedProvider
		busTargetsMu.Unlock()
	}
}

// NormalizeBusParticipantTarget returns "/a/b" for a non-empty slash-separated schema
// path (stripping any YANG module prefixes such as "/bgp:bgp/bgp:peer"), or ""
// if the input is blank or contains empty segments.
func NormalizeBusParticipantTarget(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	for i, part := range parts {
		if part == "" {
			return ""
		}
		if _, local, hasPrefix := strings.Cut(part, ":"); hasPrefix {
			if local == "" {
				return ""
			}
			parts[i] = local
		}
	}
	return "/" + strings.Join(parts, "/")
}
