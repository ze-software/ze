// Design: docs/architecture/api/architecture.md -- compiled bus RIB exchange policy, ordinary-dissemination filtering, and runtime peer-creation grants.
// Related: bus_filter.go -- CompileBus, CompiledBus, and CompiledParticipantFilter.
// Related: delivery_graph.go -- DeliveryGraph runtime queries over CompiledBus.

package server

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type busRIBRankLayer struct {
	block       plugin.BusRIBConfig
	toSources   []string
	fromSources []string
}

// EndpointFilter returns the compiled participant filter for process (an
// endpoint name), or nil if unknown. Allocates nothing.
func (b *CompiledBus) EndpointFilter(process string) *CompiledParticipantFilter {
	if b == nil {
		return nil
	}
	if process == "" {
		return nil
	}
	idx, ok := b.endpointToIdx[process]
	// refuse-by-default: guards CompiledParticipantFilter -- unknown endpoint has no compiled filter and callers branch on nil.
	if !ok {
		return nil
	}
	return b.filters[idx]
}

// SenderRIBToDisabled reports whether the endpoint named process has `rib to
// disable` in its compiled filter. Allocates nothing.
func (b *CompiledBus) SenderRIBToDisabled(process string) bool {
	return b.EndpointFilter(process).RIBToDisabled()
}

// ParticipantRIBToDisabled reports whether participantPath (canonical or
// secondary) has `rib to disable` in its compiled filter. Allocates nothing.
func (b *CompiledBus) ParticipantRIBToDisabled(participantPath string) bool {
	return b.Filter(participantPath).RIBToDisabled()
}

// ParticipantRIBFromDisabled reports whether participantPath (canonical or
// secondary) has `rib from disable` in its compiled filter. Allocates nothing.
func (b *CompiledBus) ParticipantRIBFromDisabled(participantPath string) bool {
	return b.Filter(participantPath).RIBFromDisabled()
}

// PeerRIBToDisabled reports whether the peer indexed under secondary IP addr
// has `rib to disable` in its compiled filter. Allocates nothing.
func (b *CompiledBus) PeerRIBToDisabled(addr netip.Addr) bool {
	if b == nil {
		return false
	}
	if !addr.IsValid() {
		return false
	}
	idx, ok := b.secondaryIPToIdx[addr]
	if !ok {
		return false
	}
	return b.filters[idx].RIBToDisabled()
}

// PeerRIBFromDisabled reports whether the peer indexed under secondary IP addr
// has `rib from disable` in its compiled filter. Allocates nothing.
func (b *CompiledBus) PeerRIBFromDisabled(addr netip.Addr) bool {
	if b == nil {
		return false
	}
	if !addr.IsValid() {
		return false
	}
	idx, ok := b.secondaryIPToIdx[addr]
	if !ok {
		return false
	}
	return b.filters[idx].RIBFromDisabled()
}

func secondaryPathIPAddr(path string) (netip.Addr, bool) {
	const ipSeg = "/ip/"
	idx := strings.Index(path, ipSeg)
	if idx < 0 {
		return netip.Addr{}, false
	}
	raw := path[idx+len(ipSeg):]
	if raw == "" {
		return netip.Addr{}, false
	}
	if strings.ContainsRune(raw, '/') {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr, true
}

func makeRIBRankLayer(source string, cfg plugin.BusRIBConfig) busRIBRankLayer {
	out := busRIBRankLayer{block: cfg}
	if cfg.To != "" {
		out.toSources = []string{source}
	}
	if cfg.From != "" {
		out.fromSources = []string{source}
	}
	return out
}

func mergeSameRankRIBLayer(srcA string, a plugin.BusRIBConfig, srcB string, b plugin.BusRIBConfig) busRIBRankLayer {
	out := makeRIBRankLayer(srcA, a)
	if b.To != "" {
		if out.block.To != "" {
			out.toSources = appendUniqueSource(out.toSources, srcB)
		} else {
			out.block.To = b.To
			out.toSources = []string{srcB}
		}
	}
	if b.From != "" {
		if out.block.From != "" {
			out.fromSources = appendUniqueSource(out.fromSources, srcB)
		} else {
			out.block.From = b.From
			out.fromSources = []string{srcB}
		}
	}
	return out
}

func checkSameRankRIBConflict(srcA string, a plugin.BusRIBConfig, srcB string, b plugin.BusRIBConfig) error {
	if a.To != "" && b.To != "" && a.To != b.To {
		lineA := srcA + busSepArrow + busDirRIB + busSepArrow + busKeyTo
		lineB := srcB + busSepArrow + busDirRIB + busSepArrow + busKeyTo
		return busRefusal6Error(lineA, a.To, lineB, b.To)
	}
	if a.From != "" && b.From != "" && a.From != b.From {
		lineA := srcA + busSepArrow + busDirRIB + busSepArrow + busKeyFrom
		lineB := srcB + busSepArrow + busDirRIB + busSepArrow + busKeyFrom
		return busRefusal6Error(lineA, a.From, lineB, b.From)
	}
	return nil
}

func resolveRIBFromLayers(layers []busRankLayer) (plugin.BusRIBConfig, BusRuleOrigin, BusRuleOrigin) {
	resolved := plugin.BusRIBConfig{
		To:   plugin.BusRIBEnable,
		From: plugin.BusRIBEnable,
	}
	toOrigin := BusRuleOrigin{Origin: BusOriginRegistered}
	fromOrigin := BusRuleOrigin{Origin: BusOriginRegistered}
	toSet := false
	fromSet := false
	for i := range layers {
		rl := &layers[i].rib
		if !toSet && rl.block.To != "" {
			resolved.To = rl.block.To
			toOrigin = BusRuleOrigin{
				Origin:  layers[i].origin,
				Sources: slices.Clone(rl.toSources),
			}
			toSet = true
		}
		if !fromSet && rl.block.From != "" {
			resolved.From = rl.block.From
			fromOrigin = BusRuleOrigin{
				Origin:  layers[i].origin,
				Sources: slices.Clone(rl.fromSources),
			}
			fromSet = true
		}
		if toSet && fromSet {
			break
		}
	}
	return resolved, toOrigin, fromOrigin
}

// isOrdinaryDisseminationHolder reports whether p declares at least one
// dissemination role that it does not explicitly claim.
func isOrdinaryDisseminationHolder(p *BusParticipantInput) bool {
	for i := range p.Dissemination {
		decl := &p.Dissemination[i]
		if decl.Role == "" {
			continue
		}
		if !slices.Contains(p.Claims, decl.Role) {
			return true
		}
	}
	return false
}

// ordinarySourceOnlyDirections returns the event direction bits of msg that p
// requires exclusively as a dissemination source (present in SourceReceive and
// absent from DestinationReceive) on any ordinary (non-claimed) dissemination
// declaration for msg's namespace.
//
// For bgp-rib (SourceReceive: [update-received, state], DestinationReceive:
// [state, refresh, update-sent]), this returns DirReceived for bgp:update and
// DirUnspecified for bgp:state and bgp:refresh.
func ordinarySourceOnlyDirections(p *BusParticipantInput, msg string) events.Direction {
	if len(p.Dissemination) == 0 {
		return events.DirUnspecified
	}
	msgNS, msgName, ok := events.SplitMessageName(msg)
	if !ok {
		return events.DirUnspecified
	}
	var cut events.Direction
	for i := range p.Dissemination {
		decl := &p.Dissemination[i]
		if decl.Namespace != msgNS {
			continue
		}
		if slices.Contains(p.Claims, decl.Role) {
			continue
		}
		cut |= declSourceOnlyDirections(decl, msgName)
	}
	return cut
}

func declSourceOnlyDirections(decl *rpc.DisseminationDecl, msgName string) events.Direction {
	var srcDirs events.Direction
	for _, tok := range decl.SourceReceive {
		ev, dir, known := events.SplitTypeToken(decl.Namespace, tok)
		if !known {
			continue
		}
		if ev != msgName {
			continue
		}
		srcDirs |= dir
	}
	if srcDirs == events.DirUnspecified {
		return events.DirUnspecified
	}
	var destDirs events.Direction
	for _, tok := range decl.DestinationReceive {
		ev, dir, known := events.SplitTypeToken(decl.Namespace, tok)
		if !known {
			continue
		}
		if ev != msgName {
			continue
		}
		destDirs |= dir
	}
	return srcDirs &^ destDirs
}

// matchExtraSendTarget reports whether extra contains a runtime send grant
// covering target (matching exact canonical path or resolved index).
func matchExtraSendTarget(
	extra []BusExtraSendTarget,
	target *BusParticipantInput,
	targetIdx uint32,
	pathToIdx map[string]uint32,
) (bool, string) {
	for i := range extra {
		if resolvedIdx, ok := pathToIdx[extra[i].Path]; ok && resolvedIdx == targetIdx {
			return true, extra[i].Source
		}
		if extra[i].Path == target.Path {
			return true, extra[i].Source
		}
	}
	return false, ""
}

func appendUniqueExtraSendTargets(dst, src []BusExtraSendTarget) []BusExtraSendTarget {
	for i := range src {
		exists := false
		for j := range dst {
			if dst[j].Path == src[i].Path {
				exists = true
				break
			}
		}
		if !exists {
			dst = append(dst, src[i])
		}
	}
	return dst
}
