// Design: docs/architecture/api/architecture.md -- compiled bus delivery index
// Related: bus_filter.go -- CompiledBus, CompileBus, and CompiledParticipantFilter
// Related: subscribe.go -- SubscriptionManager, the runtime event subscription table

package server

import (
	"cmp"
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DeliveryPeer describes one participant address entry published into the
// runtime DeliveryGraph. Callers supply the participant's canonical bus path,
// optional parent container path, optional secondary lookup paths, and resolved
// BusBlock.
type DeliveryPeer struct {
	// Addr is the lookup key (e.g. remote address string) used on the delivery
	// hot path.
	Addr string
	// NetworkInstance is the optional network-instance name for this peer
	// ("" or "default" means the default network instance). When empty,
	// VRF paths such as "/network/instance/<vrf>/bgp/peer/<name>" supply it.
	NetworkInstance string
	// Name is the optional configured entry name.
	Name string
	// Path is the canonical short bus path, e.g. "/proto/entry/c1".
	Path string
	// ParentPath is the optional parent container path, e.g. "/proto/container/ixp".
	ParentPath string
	// SecondaryPaths holds optional alias paths resolving to this participant.
	SecondaryPaths []string
	// Bus is the participant's resolved own BusBlock.
	Bus plugin.BusBlock
	// BusOrigin records whether Bus was written directly (BusOriginWritten) or
	// inherited from ParentPath (BusOriginInherited).
	BusOrigin BusEdgeOrigin
	// BusSource is the human-readable configuration location of Bus.
	BusSource string
	// OwnBus optionally holds the participant's unmerged own BusBlock when
	// ParentBus carries the parent container's own BusBlock separately.
	OwnBus plugin.BusBlock
	// ParentBus optionally holds the parent container's own BusBlock so
	// CompileBus attributes inherited items to ParentPath.
	ParentBus plugin.BusBlock
	// ParentBusSource is the human-readable configuration location of ParentBus.
	ParentBusSource string
	// Dynamic reports whether this participant was admitted dynamically under
	// ParentPath rather than statically configured.
	Dynamic bool
	// SourceOnly marks a node (such as a dynamic group's template) that
	// participates in dissemination source evaluation and validation without
	// becoming a live delivery target for events or commands.
	SourceOnly bool
	// CreatedBy names the authenticated bus endpoint whose command created this
	// peer at run time; empty for configured peers or operator-created peers.
	CreatedBy string
	// GrantedEndpoints holds the bus endpoint names granted send access to this
	// peer at creation time (in addition to CreatedBy).
	GrantedEndpoints []string
	// InheritedRIB holds fallback RIB exchange lines inherited from CreatedBy
	// when no explicit bus rule matches this peer's path.
	InheritedRIB plugin.BusRIBConfig
	// InheritedRIBOrigin names the peer creation source displayed for InheritedRIB.
	InheritedRIBOrigin string
	// SessionFacts optionally carries key/value session properties evaluated
	// against DisseminationProcess.ClaimSessionScope.
	SessionFacts map[string]string
}

// PeerRIBState reports the compiled RIB exchange disables for one peer.
type PeerRIBState struct {
	FromDisabled bool
	ToDisabled   bool
}

// ProcessEdges is the operator view of one endpoint's compiled delivery
// relationship with a participant address entry.
type ProcessEdges struct {
	Process string            `json:"process"`
	Path    string            `json:"path,omitempty"`
	Receive []string          `json:"receive,omitempty"`
	Send    []string          `json:"send,omitempty"`
	Origin  string            `json:"origin,omitempty"`
	Origins map[string]string `json:"origins,omitempty"`
}

// PeerEdges is the operator view of all compiled delivery relationships for
// one participant address entry.
type PeerEdges struct {
	Peer            string         `json:"peer"`
	NetworkInstance string         `json:"network-instance,omitempty"`
	Name            string         `json:"name,omitempty"`
	Path            string         `json:"path,omitempty"`
	ParentPath      string         `json:"parent-path,omitempty"`
	Dynamic         bool           `json:"dynamic,omitempty"`
	Processes       []ProcessEdges `json:"processes"`
}

// DeliveryEdge describes one compiled bus delivery relationship across any
// namespace, deduplicated per registered rule ("one registration, one line").
type DeliveryEdge struct {
	SenderPath       string              `json:"sender-path,omitempty"`
	SenderEndpoint   string              `json:"sender-endpoint,omitempty"`
	SenderGroup      string              `json:"sender-group,omitempty"`
	ReceiverPath     string              `json:"receiver-path,omitempty"`
	ReceiverEndpoint string              `json:"receiver-endpoint,omitempty"`
	ReceiverGroup    string              `json:"receiver-group,omitempty"`
	Message          string              `json:"message"`
	Origin           string              `json:"origin"`
	Source           string              `json:"source,omitempty"`
	Destinations     []string            `json:"destinations,omitempty"`
	Tags             map[string][]string `json:"tags,omitempty"`
}

// deliveryKey is one hot-path delivery lookup key. Every field is comparable so
// lookup is a single map read with zero allocations.
type deliveryKey struct {
	ns  events.NamespaceID
	et  events.EventTypeID
	dir events.Direction
}

type peerSendKey struct {
	process  string
	sendType string
}

// peerKey scopes a DeliveryGraph participant address by its normalized
// network-instance name ("" for the default instance). Comparable so hot-path
// map lookups allocate nothing.
type peerKey struct {
	instance string
	addr     string
}

func comparePeerKeys(a, b peerKey) int {
	return cmp.Or(strings.Compare(a.instance, b.instance), strings.Compare(a.addr, b.addr))
}

// DeliveryGraph is an immutable runtime delivery index backed by one
// CompiledBus snapshot. Readers take it atomically via Server.DeliveryGraph so
// reloads swap whole snapshots with zero partial state.
type DeliveryGraph struct {
	compiled           *CompiledBus
	disseminationPeers []DeliveryPeer
	peers              map[peerKey]*peerDelivery
	sourceOnlyPeers    map[peerKey]*peerDelivery
	pathToAddr         map[string]peerKey
	endpointPin        map[string]string
	dynamicGroupByPath map[string]string
	order              []peerKey
	sourceOnlyOrder    []peerKey
	namespace          string
	ns                 events.NamespaceID
}

type peerDelivery struct {
	instance        string
	name            string
	path            string
	parentPath      string
	dynamic         bool
	ribFromDisabled bool
	ribToDisabled   bool
	sessionFacts    map[string]string
	procs           []processDelivery
	receive         map[deliveryKey][]string
	sendersByType   map[string][]string
	maySend         map[peerSendKey]bool
	recvState       map[string]bool
	allProcs        []string
}

type processDelivery struct {
	name        string
	path        string
	send        []string
	origin      BusEdgeOrigin
	recvOrigins map[events.EventTypeID]BusEdgeOrigin
	sendOrigins map[string]BusEdgeOrigin
}

// emptyDeliveryGraph is returned before the first graph publication so lookups
// fail closed and never answer "everything".
var emptyDeliveryGraph = NewDeliveryGraphFromCompiled("", nil, nil)

// BuildDeliveryGraph compiles peers, central busCfg, and extraEndpoints into
// one CompiledBus and builds the runtime DeliveryGraph over it.
func BuildDeliveryGraph(
	namespace string,
	peers []DeliveryPeer,
	busCfg plugin.BusConfig,
	extraEndpoints []BusParticipantInput,
) (*DeliveryGraph, error) {
	return buildDeliveryGraph(namespace, peers, busCfg, extraEndpoints, nil)
}

func buildDeliveryGraph(
	namespace string, peers []DeliveryPeer, busCfg plugin.BusConfig, extraEndpoints []BusParticipantInput,
	held []busTagSource,
) (*DeliveryGraph, error) {
	defaultSends, defaultReceives := defaultNamespaceDeclarations(namespace)
	inputs := make([]BusParticipantInput, 0, len(peers)+len(extraEndpoints))
	seenPaths := make(map[string]bool, len(peers)+len(extraEndpoints))
	type parentBusSpec struct {
		block  plugin.BusBlock
		source string
	}
	parentContainers := make(map[string]bool)
	parentOwnBus := make(map[string]parentBusSpec)
	extraTargetsByEndpoint := make(map[string][]BusExtraSendTarget)

	for i := range peers {
		p := &peers[i]
		if p.Addr == "" && p.Path == "" {
			continue
		}
		pPath := deliveryPeerPath(namespace, p)
		if pPath == "" {
			continue
		}
		if seenPaths[pPath] {
			continue
		}
		seenPaths[pPath] = true

		hasParentBus := p.ParentPath != "" && !p.ParentBus.IsEmpty()
		var ownBlock plugin.BusBlock
		var ownOrigin BusEdgeOrigin
		var ownSource string
		if hasParentBus {
			ownBlock = p.OwnBus.Clone()
			if !ownBlock.IsEmpty() {
				ownOrigin = BusOriginWritten
				ownSource = pPath + " > bus"
			}
			if _, exists := parentOwnBus[p.ParentPath]; !exists {
				src := p.ParentBusSource
				if src == "" {
					src = p.ParentPath + " > bus"
				}
				parentOwnBus[p.ParentPath] = parentBusSpec{
					block:  p.ParentBus.Clone(),
					source: src,
				}
			}
		} else {
			ownBlock = p.Bus.Clone()
			ownOrigin = p.BusOrigin
			ownSource = p.BusSource
		}

		creatorEP := normalizeEndpointName(p.CreatedBy)
		inheritedRIBSrc := p.InheritedRIBOrigin
		if inheritedRIBSrc == "" && !p.InheritedRIB.IsEmpty() && creatorEP != "" {
			inheritedRIBSrc = "peer creation by " + plugin.EndpointPath(creatorEP)
		}

		input := BusParticipantInput{
			Path:               pPath,
			SecondaryPaths:     slices.Clone(p.SecondaryPaths),
			ParentPath:         p.ParentPath,
			Sends:              defaultSends,
			Receives:           defaultReceives,
			OwnBlock:           ownBlock,
			OwnOrigin:          ownOrigin,
			OwnSource:          ownSource,
			InheritedRIB:       p.InheritedRIB,
			InheritedRIBSource: inheritedRIBSrc,
			SourceOnly:         p.SourceOnly,
		}
		applyCentralOverrideToInput(&input, busCfg, !hasParentBus)
		inputs = append(inputs, input)

		if !p.SourceOnly {
			recordCreatedPeerSendGrants(extraTargetsByEndpoint, pPath, creatorEP, p.GrantedEndpoints)
		}

		if p.ParentPath != "" {
			parentContainers[p.ParentPath] = true
		}
	}

	for i := range extraEndpoints {
		ep := extraEndpoints[i]
		if ep.Path == "" && ep.EndpointName != "" {
			ep.Path = plugin.EndpointPath(ep.EndpointName)
		}
		if ep.Path == "" {
			continue
		}
		if seenPaths[ep.Path] {
			continue
		}
		seenPaths[ep.Path] = true
		if !ep.DisseminationExplicit && len(ep.Dissemination) == 0 && ep.EndpointName != "" {
			if reg := registry.LookupWithoutYANG(ep.EndpointName); reg != nil && len(reg.Dissemination) > 0 {
				ep.Dissemination = reg.Dissemination
				ep.Claims = reg.Claims
			}
		}
		applyEndpointBusConfig(&ep, busCfg)
		if extras := extraTargetsByEndpoint[ep.EndpointName]; len(extras) > 0 {
			ep.ExtraSendTargets = appendUniqueExtraSendTargets(ep.ExtraSendTargets, extras)
		}
		inputs = append(inputs, ep)
	}

	// Ensure referenced parent container paths exist as container participants
	// so parent own bus blocks and bus > participant overrides inherit and
	// prefix paths resolve.
	for _, parentPath := range slices.Sorted(maps.Keys(parentContainers)) {
		if seenPaths[parentPath] {
			continue
		}
		seenPaths[parentPath] = true
		cInput := BusParticipantInput{Path: parentPath, PureContainer: true}
		if spec, ok := parentOwnBus[parentPath]; ok {
			if !spec.block.IsEmpty() {
				cInput.OwnBlock = spec.block.Clone()
				cInput.OwnOrigin = BusOriginWritten
				cInput.OwnSource = spec.source
			}
		}
		if ov, ok := busCfg.Participants[parentPath]; ok {
			cInput.BusSideBlock = ov.Block.Clone()
			cInput.BusSideSource = ov.Source
		}
		inputs = append(inputs, cInput)
	}

	compiled, err := compileBus(NewTagInterner(), inputs, held)
	if err != nil {
		return nil, err
	}
	return NewDeliveryGraphFromCompiled(namespace, peers, compiled), nil
}

// NewDeliveryGraphFromCompiled builds a zero-alloc runtime DeliveryGraph index
// over an already-compiled CompiledBus snapshot.
func NewDeliveryGraphFromCompiled(namespace string, peers []DeliveryPeer, compiled *CompiledBus) *DeliveryGraph {
	nsID := events.LookupNamespaceID(namespace)
	stateETID := events.LookupEventTypeID("state")
	endpointPin := make(map[string]string)
	if compiled != nil {
		for _, f := range compiled.filters {
			if f == nil {
				continue
			}
			if f.EndpointName == "" {
				continue
			}
			if pin := normalizePeerInstance(f.NetworkInstance); pin != "" {
				endpointPin[f.EndpointName] = pin
			}
		}
	}
	g := &DeliveryGraph{
		compiled:           compiled,
		disseminationPeers: cloneDeliveryPeers(peers),
		peers:              make(map[peerKey]*peerDelivery, len(peers)),
		sourceOnlyPeers:    make(map[peerKey]*peerDelivery),
		pathToAddr:         make(map[string]peerKey, len(peers)*2),
		endpointPin:        endpointPin,
		dynamicGroupByPath: make(map[string]string),
		order:              make([]peerKey, 0, len(peers)),
		namespace:          namespace,
		ns:                 nsID,
	}

	for i := range peers {
		p := &peers[i]
		pPath := deliveryPeerPath(namespace, p)
		inst := deliveryPeerInstance(p)
		if p.SourceOnly {
			addrKey := p.Addr
			if addrKey == "" {
				addrKey = pPath
			}
			if addrKey == "" {
				continue
			}
			pk := peerKey{instance: inst, addr: addrKey}
			pd := &peerDelivery{
				instance:      inst,
				name:          p.Name,
				path:          pPath,
				parentPath:    p.ParentPath,
				dynamic:       p.Dynamic,
				sessionFacts:  maps.Clone(p.SessionFacts),
				receive:       make(map[deliveryKey][]string),
				sendersByType: make(map[string][]string),
				maySend:       make(map[peerSendKey]bool),
				recvState:     make(map[string]bool),
			}
			if compiled != nil {
				populatePeerDeliveryFromCompiled(pd, namespace, nsID, stateETID, pPath, compiled, endpointPin)
				if f := compiled.Filter(pPath); f != nil {
					pd.ribFromDisabled = f.RIBFromDisabled()
					pd.ribToDisabled = f.RIBToDisabled()
				}
			}
			if _, exists := g.sourceOnlyPeers[pk]; !exists {
				g.sourceOnlyOrder = append(g.sourceOnlyOrder, pk)
			}
			g.sourceOnlyPeers[pk] = pd
			continue
		}
		if p.Addr == "" {
			continue
		}
		pk := peerKey{instance: inst, addr: p.Addr}
		g.pathToAddr[pPath] = pk
		for _, sp := range p.SecondaryPaths {
			if sp != "" {
				g.pathToAddr[sp] = pk
			}
		}

		isDynamic := p.Dynamic
		if !isDynamic && p.ParentPath != "" && !plugin.PathCovers(p.ParentPath, pPath) {
			isDynamic = true
		}
		if isDynamic && p.ParentPath != "" {
			g.dynamicGroupByPath[pPath] = p.ParentPath
			for _, sp := range p.SecondaryPaths {
				if sp != "" {
					g.dynamicGroupByPath[sp] = p.ParentPath
				}
			}
		}

		pd := &peerDelivery{
			instance:      inst,
			name:          p.Name,
			path:          pPath,
			parentPath:    p.ParentPath,
			dynamic:       isDynamic,
			sessionFacts:  maps.Clone(p.SessionFacts),
			receive:       make(map[deliveryKey][]string),
			sendersByType: make(map[string][]string),
			maySend:       make(map[peerSendKey]bool),
			recvState:     make(map[string]bool),
		}

		if compiled != nil {
			populatePeerDeliveryFromCompiled(pd, namespace, nsID, stateETID, pPath, compiled, endpointPin)
			if f := compiled.Filter(pPath); f != nil {
				pd.ribFromDisabled = f.RIBFromDisabled()
				pd.ribToDisabled = f.RIBToDisabled()
			}
		}

		if _, exists := g.peers[pk]; !exists {
			g.order = append(g.order, pk)
		}
		g.peers[pk] = pd
	}

	slices.SortFunc(g.order, comparePeerKeys)
	slices.SortFunc(g.sourceOnlyOrder, comparePeerKeys)
	return g
}

func endpointPermittedForInstance(epName, peerInstance string, endpointPin map[string]string) bool {
	if len(endpointPin) == 0 {
		return true
	}
	if pin, pinned := endpointPin[epName]; pinned {
		return pin == peerInstance
	}
	return true
}

func populatePeerDeliveryFromCompiled(
	pd *peerDelivery,
	namespace string,
	nsID events.NamespaceID,
	stateETID events.EventTypeID,
	pPath string,
	compiled *CompiledBus,
	endpointPin map[string]string,
) {
	procMeta := make(map[string]*processDelivery)
	ensureProc := func(epName, epPath string, origin BusEdgeOrigin) *processDelivery {
		pm, ok := procMeta[epName]
		if ok {
			pm.origin = strongerEdgeOrigin(pm.origin, origin)
		} else {
			pm = &processDelivery{
				name:        epName,
				path:        epPath,
				origin:      origin,
				recvOrigins: make(map[events.EventTypeID]BusEdgeOrigin),
				sendOrigins: make(map[string]BusEdgeOrigin),
			}
			procMeta[epName] = pm
		}
		return pm
	}

	// 1. Index outbound events emitted by this participant (deliveryIndex).
	if senderIdx, ok := compiled.pathToIdx[pPath]; ok {
		for k, entry := range compiled.deliveryIndex {
			if k.senderIdx != senderIdx {
				continue
			}
			dk := deliveryKey{ns: k.ns, et: k.et, dir: k.dir}
			names := make([]string, 0, len(entry.receivers))
			for i := range entry.receivers {
				r := &entry.receivers[i]
				if r.EndpointName == "" {
					continue
				}
				epName := r.EndpointName
				if !endpointPermittedForInstance(epName, pd.instance, endpointPin) {
					continue
				}
				if !slices.Contains(names, epName) {
					names = append(names, epName)
				}
				pm := ensureProc(epName, r.Path, r.Origin)
				if prev, exists := pm.recvOrigins[k.et]; exists {
					pm.recvOrigins[k.et] = strongerEdgeOrigin(prev, r.Origin)
				} else {
					pm.recvOrigins[k.et] = r.Origin
				}
				if k.ns == nsID && stateETID != events.EventTypeUnknown && k.et == stateETID && k.dir == events.DirUnspecified {
					pd.recvState[epName] = true
				}
			}
			slices.Sort(names)
			if len(names) > 0 {
				pd.receive[dk] = names
			}
		}
	}

	// 2. Index inbound send permissions from every other participant to pPath.
	for _, sFilter := range compiled.filters {
		if sFilter == nil {
			continue
		}
		if sFilter.Path == pPath {
			continue
		}
		epName := sFilter.EndpointName
		if epName == "" {
			continue
		}
		if !endpointPermittedForInstance(epName, pd.instance, endpointPin) {
			continue
		}
		for _, msg := range slices.Sorted(maps.Keys(sFilter.SendRules)) {
			if strings.HasPrefix(msg, busCLIPrefix) {
				continue
			}
			msgNS, bareName, hasNS := events.SplitMessageName(msg)
			if namespace != "" && (!hasNS || msgNS != namespace) {
				continue
			}
			allowed, _ := compiled.MaySend(sFilter.Path, msg, pPath)
			if !allowed {
				continue
			}
			rule := sFilter.SendRules[msg]
			origin := BusOriginRegistered
			if rule != nil {
				if rule.ToOrigin.Origin != BusOriginRegistered {
					origin = rule.ToOrigin.Origin
				} else if rule.AllowOrigin.Origin != BusOriginRegistered {
					origin = rule.AllowOrigin.Origin
				}
			}
			pm := ensureProc(epName, sFilter.Path, origin)

			pd.maySend[peerSendKey{process: epName, sendType: msg}] = true
			pd.sendersByType[msg] = appendUniqueSorted(pd.sendersByType[msg], epName)

			displayToken := msg
			if hasNS && msgNS == namespace {
				pd.maySend[peerSendKey{process: epName, sendType: bareName}] = true
				pd.sendersByType[bareName] = appendUniqueSorted(pd.sendersByType[bareName], epName)
				displayToken = bareName
			}
			if !slices.Contains(pm.send, displayToken) {
				pm.send = append(pm.send, displayToken)
			}
			if prev, exists := pm.sendOrigins[displayToken]; exists {
				pm.sendOrigins[displayToken] = strongerEdgeOrigin(prev, origin)
			} else {
				pm.sendOrigins[displayToken] = origin
			}
		}
	}

	procNames := slices.Sorted(maps.Keys(procMeta))
	pd.allProcs = procNames
	pd.procs = make([]processDelivery, 0, len(procNames))
	for _, name := range procNames {
		pm := procMeta[name]
		slices.Sort(pm.send)
		pd.procs = append(pd.procs, *pm)
	}
}

func strongerEdgeOrigin(cur, next BusEdgeOrigin) BusEdgeOrigin {
	if edgeOriginPriority(next) > edgeOriginPriority(cur) {
		return next
	}
	return cur
}

func edgeOriginPriority(o BusEdgeOrigin) int {
	switch o {
	case BusOriginRequired:
		return 5
	case BusOriginWritten:
		return 4
	case BusOriginInherited:
		return 3
	case BusOriginRegistered:
		return 2
	case BusOriginDormant:
		return 1
	default:
		panic("BUG: server: invalid BusEdgeOrigin value")
	}
}

func appendUniqueSorted(list []string, val string) []string {
	if slices.Contains(list, val) {
		return list
	}
	list = append(list, val)
	slices.Sort(list)
	return list
}

func cloneDeliveryPeers(peers []DeliveryPeer) []DeliveryPeer {
	if len(peers) == 0 {
		return nil
	}
	out := make([]DeliveryPeer, len(peers))
	for i := range peers {
		out[i] = DeliveryPeer{
			Addr:               peers[i].Addr,
			NetworkInstance:    peers[i].NetworkInstance,
			Name:               peers[i].Name,
			Path:               peers[i].Path,
			ParentPath:         peers[i].ParentPath,
			SecondaryPaths:     slices.Clone(peers[i].SecondaryPaths),
			Bus:                peers[i].Bus.Clone(),
			BusOrigin:          peers[i].BusOrigin,
			BusSource:          peers[i].BusSource,
			OwnBus:             peers[i].OwnBus.Clone(),
			ParentBus:          peers[i].ParentBus.Clone(),
			ParentBusSource:    peers[i].ParentBusSource,
			Dynamic:            peers[i].Dynamic,
			SourceOnly:         peers[i].SourceOnly,
			CreatedBy:          peers[i].CreatedBy,
			GrantedEndpoints:   slices.Clone(peers[i].GrantedEndpoints),
			InheritedRIB:       peers[i].InheritedRIB,
			InheritedRIBOrigin: peers[i].InheritedRIBOrigin,
			SessionFacts:       maps.Clone(peers[i].SessionFacts),
		}
	}
	return out
}

func deliveryPeerInstance(p *DeliveryPeer) string {
	if p == nil {
		return ""
	}
	if p.NetworkInstance != "" {
		return normalizePeerInstance(p.NetworkInstance)
	}
	if inst := networkInstanceFromBusPath(p.Path); inst != "" {
		return inst
	}
	return networkInstanceFromBusPath(p.ParentPath)
}

func deliveryPeerPath(namespace string, p *DeliveryPeer) string {
	if p.Path != "" {
		return p.Path
	}
	var tb textbuf.Buffer
	prefix := namespace
	if prefix == "" {
		prefix = "participant"
	}
	if inst := normalizePeerInstance(p.NetworkInstance); inst != "" {
		tb.Str(networkInstancePathPrefix).Str(inst)
	}
	if p.Name != "" {
		return tb.Byte('/').Str(prefix).Str("/entry/").Str(p.Name).String()
	}
	if p.Addr == "" {
		return ""
	}
	return tb.Byte('/').Str(prefix).Byte('/').Str(p.Addr).String()
}

func defaultNamespaceDeclarations(namespace string) ([]rpc.MessageSendDecl, []rpc.MessageReceiveDecl) {
	if namespace == "" {
		return nil, nil
	}
	if reg := registry.LookupWithoutYANG(namespace); reg != nil {
		if len(reg.Sends) > 0 {
			return reg.Sends, reg.Receives
		}
		if len(reg.Receives) > 0 {
			return reg.Sends, reg.Receives
		}
	}

	// Fallback for standalone or test namespaces without a compiled-in plugin
	// registration: derive sends and receives from the events registry.
	var sends []rpc.MessageSendDecl
	var receives []rpc.MessageReceiveDecl
	seen := make(map[string]bool)

	for _, def := range events.AllMessages() {
		if def.Namespace != namespace {
			continue
		}
		full := def.FullName()
		seen[full] = true
		sends = append(sends, rpc.MessageSendDecl{
			Message:             full,
			Tags:                eventTagsToRPCTags(def.Tags),
			DefaultDestinations: slices.Clone(def.DefaultDestinations),
		})
		receives = append(receives, rpc.MessageReceiveDecl{Message: full})
	}

	dirTags := []rpc.MessageTagDecl{{
		Name:   events.TagDirection,
		Values: []string{events.DirectionReceived, events.DirectionSent},
	}}
	types := events.AllEventTypes()[namespace]
	slices.Sort(types)
	for _, et := range types {
		var tb textbuf.Buffer
		full := tb.Str(namespace).Byte(':').Str(et).String()
		if seen[full] {
			continue
		}
		seen[full] = true
		sends = append(sends, rpc.MessageSendDecl{
			Message: full,
			Tags:    dirTags,
		})
		receives = append(receives, rpc.MessageReceiveDecl{Message: full})
	}
	return sends, receives
}

func applyCentralOverrideToInput(input *BusParticipantInput, busCfg plugin.BusConfig, includeParentOverride bool) {
	if len(busCfg.Participants) == 0 {
		return
	}
	if ov, ok := busCfg.Participants[input.Path]; ok {
		input.BusSideBlock = ov.Block.Clone()
		input.BusSideSource = ov.Source
	}
	if input.BusSideBlock.IsEmpty() {
		for _, sp := range input.SecondaryPaths {
			if ov, ok := busCfg.Participants[sp]; ok {
				input.BusSideBlock = ov.Block.Clone()
				input.BusSideSource = ov.Source
				break
			}
		}
	}
	if !includeParentOverride {
		return
	}
	if input.ParentPath != "" {
		if ov, ok := busCfg.Participants[input.ParentPath]; ok {
			input.ParentBusSideBlock = ov.Block.Clone()
			input.ParentBusSideSource = ov.Source
			return
		}
	}
	// Walk ancestor prefixes of input.Path (e.g. "/bgp/peer/p1" -> "/bgp") so
	// central prefix overrides like `bus { participant /bgp { ... } }` inherit
	// into covered participants at runtime.
	cur := input.Path
	for {
		slash := strings.LastIndexByte(cur, '/')
		if slash <= 0 {
			break
		}
		cur = cur[:slash]
		if ov, ok := busCfg.Participants[cur]; ok {
			input.ParentBusSideBlock = ov.Block.Clone()
			input.ParentBusSideSource = ov.Source
			break
		}
	}
}

func normalizeEndpointName(raw string) string {
	return strings.TrimPrefix(raw, plugin.BusEndpointPathPrefix)
}

func recordCreatedPeerSendGrants(
	dst map[string][]BusExtraSendTarget,
	peerPath, creatorEP string,
	grantedEndpoints []string,
) {
	if creatorEP == "" && len(grantedEndpoints) == 0 {
		return
	}
	var srcBuf textbuf.Buffer
	srcBuf.Str("peer creation of ").Str(peerPath)
	if creatorEP != "" {
		srcBuf.Str(" by ").Str(plugin.EndpointPath(creatorEP))
	}
	target := BusExtraSendTarget{
		Path:   peerPath,
		Source: srcBuf.String(),
	}
	if creatorEP != "" {
		dst[creatorEP] = appendUniqueExtraSendTargets(dst[creatorEP], []BusExtraSendTarget{target})
	}
	for _, rawEP := range grantedEndpoints {
		epName := normalizeEndpointName(rawEP)
		if epName == "" {
			continue
		}
		dst[epName] = appendUniqueExtraSendTargets(dst[epName], []BusExtraSendTarget{target})
	}
}

func applyEndpointBusConfig(ep *BusParticipantInput, busCfg plugin.BusConfig) {
	if ep.BusSideBlock.IsEmpty() {
		if blk, ok := busCfg.Endpoints[ep.EndpointName]; ok && !blk.IsEmpty() {
			ep.BusSideBlock = blk.Clone()
			ep.BusSideSource = "bus > endpoint " + ep.EndpointName
		}
	}
	if ov, ok := busCfg.Participants[ep.Path]; ok && !ov.Block.IsEmpty() {
		if ep.BusSideBlock.IsEmpty() {
			ep.BusSideBlock = ov.Block.Clone()
			ep.BusSideSource = ov.Source
		} else if ep.OwnBlock.IsEmpty() {
			ep.OwnBlock = ov.Block.Clone()
			ep.OwnSource = ov.Source
		}
	}
	for _, sp := range ep.SecondaryPaths {
		if ov, ok := busCfg.Participants[sp]; ok && !ov.Block.IsEmpty() {
			if ep.BusSideBlock.IsEmpty() {
				ep.BusSideBlock = ov.Block.Clone()
				ep.BusSideSource = ov.Source
				break
			}
			if ep.OwnBlock.IsEmpty() {
				ep.OwnBlock = ov.Block.Clone()
				ep.OwnSource = ov.Source
				break
			}
		}
	}
	if ep.ParentBusSideBlock.IsEmpty() && len(busCfg.Participants) > 0 {
		cur := ep.Path
		for {
			slash := strings.LastIndexByte(cur, '/')
			if slash <= 0 {
				break
			}
			cur = cur[:slash]
			if ov, ok := busCfg.Participants[cur]; ok && !ov.Block.IsEmpty() {
				ep.ParentBusSideBlock = ov.Block.Clone()
				ep.ParentBusSideSource = ov.Source
				break
			}
		}
	}
}

// Compiled returns the underlying CompiledBus snapshot, or nil for the empty
// graph.
func (g *DeliveryGraph) Compiled() *CompiledBus {
	if g == nil {
		return nil
	}
	return g.compiled
}

// EndpointNetworkInstance returns the normalized VRF pin of endpointName, or
// empty string when endpointName is not pinned to a named network instance.
// Allocates nothing.
func (g *DeliveryGraph) EndpointNetworkInstance(endpointName string) string {
	if g == nil {
		return ""
	}
	return g.endpointPin[endpointName]
}

// RecipientOmitInstance reports whether outbound BGP events formatted for
// endpointName must omit the wire "network-instance" field (true for
// VRF-pinned external/ExaBGP endpoints so unmodified scripts receive standard
// default-shaped bytes). Allocates nothing.
func (g *DeliveryGraph) RecipientOmitInstance(endpointName string) bool {
	return g.EndpointNetworkInstance(endpointName) != ""
}

// PeerRIBState returns the compiled RIB exchange disables for peerAddr in the
// default network instance. Allocates nothing.
func (g *DeliveryGraph) PeerRIBState(peerAddr string) PeerRIBState {
	return g.PeerRIBStateInInstance("", peerAddr)
}

// PeerRIBStateInInstance returns the compiled RIB exchange disables for
// (instance, peerAddr). Allocates nothing.
func (g *DeliveryGraph) PeerRIBStateInInstance(instance, peerAddr string) PeerRIBState {
	if g == nil {
		return PeerRIBState{}
	}
	pd := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	// refuse-by-default: guards Server.ResolveDisseminationOwnerWithRIB -- an absent peer carries no compiled rib disable lines, so default-enabled PeerRIBState is intentional.
	if pd == nil {
		return PeerRIBState{}
	}
	return PeerRIBState{
		FromDisabled: pd.ribFromDisabled,
		ToDisabled:   pd.ribToDisabled,
	}
}

// PeerRIBFromDisabled reports whether the peer at addr in the default network
// instance has `rib from disable` in its compiled bus filter.
func (g *DeliveryGraph) PeerRIBFromDisabled(addr netip.Addr) bool {
	return g.PeerRIBFromDisabledInInstance("", addr)
}

// PeerRIBFromDisabledInInstance reports whether (instance, addr) has
// `rib from disable` in its compiled bus filter.
func (g *DeliveryGraph) PeerRIBFromDisabledInInstance(instance string, addr netip.Addr) bool {
	if g == nil {
		return false
	}
	if !addr.IsValid() {
		return false
	}
	return g.PeerRIBFromDisabledAddrInInstance(instance, addr.String())
}

// PeerRIBToDisabled reports whether the peer at addr in the default network
// instance has `rib to disable` in its compiled bus filter.
func (g *DeliveryGraph) PeerRIBToDisabled(addr netip.Addr) bool {
	return g.PeerRIBToDisabledInInstance("", addr)
}

// PeerRIBToDisabledInInstance reports whether (instance, addr) has
// `rib to disable` in its compiled bus filter.
func (g *DeliveryGraph) PeerRIBToDisabledInInstance(instance string, addr netip.Addr) bool {
	if g == nil {
		return false
	}
	if !addr.IsValid() {
		return false
	}
	return g.PeerRIBToDisabledAddrInInstance(instance, addr.String())
}

// PeerRIBFromDisabledAddr reports whether peerAddr in the default network
// instance has `rib from disable` in its compiled bus filter. Allocates nothing.
func (g *DeliveryGraph) PeerRIBFromDisabledAddr(peerAddr string) bool {
	return g.PeerRIBFromDisabledAddrInInstance("", peerAddr)
}

// PeerRIBFromDisabledAddrInInstance reports whether (instance, peerAddr) has
// `rib from disable` in its compiled bus filter. Allocates nothing.
func (g *DeliveryGraph) PeerRIBFromDisabledAddrInInstance(instance, peerAddr string) bool {
	return g.PeerRIBStateInInstance(instance, peerAddr).FromDisabled
}

// PeerRIBToDisabledAddr reports whether peerAddr in the default network
// instance has `rib to disable` in its compiled bus filter. Allocates nothing.
func (g *DeliveryGraph) PeerRIBToDisabledAddr(peerAddr string) bool {
	return g.PeerRIBToDisabledAddrInInstance("", peerAddr)
}

// PeerRIBToDisabledAddrInInstance reports whether (instance, peerAddr) has
// `rib to disable` in its compiled bus filter. Allocates nothing.
func (g *DeliveryGraph) PeerRIBToDisabledAddrInInstance(instance, peerAddr string) bool {
	return g.PeerRIBStateInInstance(instance, peerAddr).ToDisabled
}

// SenderRIBToDisabled reports whether the endpoint named process has `rib to
// disable` in its compiled bus filter. Allocates nothing.
func (g *DeliveryGraph) SenderRIBToDisabled(process string) bool {
	if g == nil {
		return false
	}
	return g.compiled.SenderRIBToDisabled(process)
}

// Receivers returns the endpoint names that receive (ns, et, dir) from
// peerAddr in the default network instance. It performs a single map lookup
// after resolving peerAddr and allocates nothing; callers MUST treat the
// returned slice as read-only.
func (g *DeliveryGraph) Receivers(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr string) []string {
	return g.ReceiversInInstance("", ns, et, dir, peerAddr)
}

// ReceiversInInstance returns the endpoint names that receive (ns, et, dir)
// from (instance, peerAddr). Allocates nothing; callers MUST treat the returned
// slice as read-only.
func (g *DeliveryGraph) ReceiversInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr string) []string {
	if g == nil {
		return nil
	}
	pd := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	if pd == nil {
		return nil
	}
	return pd.receive[deliveryKey{ns: ns, et: et, dir: dir}]
}

// ReceiversForPeer returns the sorted endpoint names receiving (ns, et, dir)
// from peerAddr in the default network instance with zero heap allocations.
func (g *DeliveryGraph) ReceiversForPeer(peerAddr string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction) []string {
	return g.ReceiversInInstance("", ns, et, dir, peerAddr)
}

// ReceiversForPeerInInstance returns the sorted endpoint names receiving
// (ns, et, dir) from (instance, peerAddr) with zero heap allocations.
func (g *DeliveryGraph) ReceiversForPeerInInstance(instance, peerAddr string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction) []string {
	return g.ReceiversInInstance(instance, ns, et, dir, peerAddr)
}

// MaySend reports whether processName is permitted to send sendType (either a
// bare token such as "update" or a qualified message name such as
// "bgp:update") to peerAddr in the default network instance. Allocates nothing
// on the hot path.
func (g *DeliveryGraph) MaySend(peerAddr, processName, sendType string) bool {
	return g.MaySendInInstance("", peerAddr, processName, sendType)
}

// MaySendInInstance reports whether processName is permitted to send sendType
// to (instance, peerAddr). Allocates nothing on the hot path.
func (g *DeliveryGraph) MaySendInInstance(instance, peerAddr, processName, sendType string) bool {
	if g == nil {
		return false
	}
	pd := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	if pd == nil {
		return false
	}
	return pd.maySend[peerSendKey{process: processName, sendType: sendType}]
}

// SendersForPeer returns the sorted endpoint names permitted to send sendType
// (bare or qualified) to peerAddr in the default network instance. Allocates
// nothing; callers MUST treat the returned slice as read-only.
func (g *DeliveryGraph) SendersForPeer(peerAddr, sendType string) []string {
	return g.SendersForPeerInInstance("", peerAddr, sendType)
}

// SendersForPeerInInstance returns the sorted endpoint names permitted to send
// sendType (bare or qualified) to (instance, peerAddr). Allocates nothing;
// callers MUST treat the returned slice as read-only.
func (g *DeliveryGraph) SendersForPeerInInstance(instance, peerAddr, sendType string) []string {
	if g == nil {
		return nil
	}
	pd := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	// refuse-by-default: guards sendersByType -- unknown participant has no senders.
	if pd == nil {
		return nil
	}
	return pd.sendersByType[sendType]
}

// ParticipantPathForAddr returns the canonical short bus path for peerAddr in
// the default network instance, or empty when peerAddr is unknown.
func (g *DeliveryGraph) ParticipantPathForAddr(peerAddr string) string {
	return g.ParticipantPathForAddrInInstance("", peerAddr)
}

// ParticipantPathForAddrInInstance returns the canonical short bus path for
// (instance, peerAddr), or empty when unknown.
func (g *DeliveryGraph) ParticipantPathForAddrInInstance(instance, peerAddr string) string {
	if g == nil {
		return ""
	}
	pd := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	// refuse-by-default: guards DeliveryGraph.Inspect -- unknown address has no registered path.
	if pd == nil {
		return ""
	}
	return pd.path
}

// ProcessReceivesState reports whether processName receives state events from
// peerAddr in the default network instance. Allocates nothing.
func (g *DeliveryGraph) ProcessReceivesState(peerAddr, processName string) bool {
	return g.ProcessReceivesStateInInstance("", peerAddr, processName)
}

// ProcessReceivesStateInInstance reports whether processName receives state
// events from (instance, peerAddr). Allocates nothing.
func (g *DeliveryGraph) ProcessReceivesStateInInstance(instance, peerAddr, processName string) bool {
	if g == nil {
		return false
	}
	pd := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	if pd == nil {
		return false
	}
	return pd.recvState[processName]
}

// ProcessListForPeer returns the sorted list of all endpoint names interacting
// (receiving or sending) with peerAddr in the default network instance. Callers
// MUST treat the returned slice as read-only.
func (g *DeliveryGraph) ProcessListForPeer(peerAddr string) []string {
	return g.ProcessListForPeerInInstance("", peerAddr)
}

// ProcessListForPeerInInstance returns the sorted list of all endpoint names
// interacting (receiving or sending) with (instance, peerAddr). Callers MUST
// treat the returned slice as read-only.
func (g *DeliveryGraph) ProcessListForPeerInInstance(instance, peerAddr string) []string {
	if g == nil {
		return nil
	}
	pd := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	// refuse-by-default: guards allProcs -- unknown participant has no endpoint edges.
	if pd == nil {
		return nil
	}
	return pd.allProcs
}

// EdgeDiff compares g (previous graph) against next for peerAddr in the default
// network instance and returns the sorted endpoint names added in next and
// removed from g.
func (g *DeliveryGraph) EdgeDiff(next *DeliveryGraph, peerAddr string) (added, removed []string) {
	return g.EdgeDiffInInstance(next, "", peerAddr)
}

// EdgeDiffInInstance compares g (previous graph) against next for
// (instance, peerAddr) and returns the sorted endpoint names added in next and
// removed from g.
func (g *DeliveryGraph) EdgeDiffInInstance(next *DeliveryGraph, instance, peerAddr string) (added, removed []string) {
	oldList := g.ProcessListForPeerInInstance(instance, peerAddr)
	newList := next.ProcessListForPeerInInstance(instance, peerAddr)
	for _, name := range newList {
		if !slices.Contains(oldList, name) {
			added = append(added, name)
		}
	}
	for _, name := range oldList {
		if !slices.Contains(newList, name) {
			removed = append(removed, name)
		}
	}
	return added, removed
}

// endpointFilter returns the immutable compiled entry, including a singleton
// participant filed under its schema path instead of its endpoint alias.
func (g *DeliveryGraph) endpointFilter(name string) *CompiledParticipantFilter {
	// refuse-by-default: guards Stage2FilterFor -- an absent graph has no endpoint projection.
	if g == nil {
		return nil
	}
	// refuse-by-default: guards Stage2FilterFor -- before compilation no participant filter is available.
	if g.compiled == nil {
		return nil
	}
	if name == "" {
		return nil
	}
	return findEndpointFilter(g.compiled, name, plugin.EndpointPath(name))
}

// HasEndpoint reports whether endpointName is a compiled participant in g.
func (g *DeliveryGraph) HasEndpoint(endpointName string) bool {
	return g.endpointFilter(endpointName) != nil
}

// Stage2FilterFor projects the compiled bus filter of endpointName into the
// wire rpc.BusParticipantFilter shape, attaching resolved remote addresses to
// every target participant. Returns nil when endpointName is not present in
// the compiled bus.
func (g *DeliveryGraph) Stage2FilterFor(endpointName string) *rpc.BusParticipantFilter {
	return g.projectParticipantFilter(g.endpointFilter(endpointName))
}

func (g *DeliveryGraph) projectParticipantFilter(f *CompiledParticipantFilter) *rpc.BusParticipantFilter {
	// refuse-by-default: guards BusParticipantFilter -- unknown endpoint receives no Stage 2 filter.
	if f == nil {
		return nil
	}

	buildTarget := func(targetPath string) rpc.BusFilterTarget {
		t := rpc.BusFilterTarget{
			Path:    targetPath,
			Address: g.pathToAddr[targetPath].addr,
		}
		if tf := g.compiled.Filter(targetPath); tf != nil {
			t.EndpointName = tf.EndpointName
			t.SecondaryPaths = slices.Clone(tf.SecondaryPaths)
			if t.Address == "" {
				for _, sp := range tf.SecondaryPaths {
					if pk, ok := g.pathToAddr[sp]; ok && pk.addr != "" {
						t.Address = pk.addr
						break
					}
				}
			}
		}
		return t
	}

	out := &rpc.BusParticipantFilter{
		ParticipantPath: f.Path,
		EndpointName:    f.EndpointName,
		SendAll:         f.SendAllowAllDeclared,
		SendNone:        f.SendAllowNone,
		SendToAll:       f.SendToAll,
		SendToNone:      f.SendToNone,
		ReceiveAll:      f.ReceiveAllowAllDeclared,
		ReceiveNone:     f.ReceiveAllowNone,
		ReceiveFromAll:  f.ReceiveFromAll,
		ReceiveFromNone: f.ReceiveFromNone,
	}

	for _, msg := range slices.Sorted(maps.Keys(f.SendRules)) {
		r := f.SendRules[msg]
		if r == nil {
			continue
		}
		targets := make([]rpc.BusFilterTarget, 0, len(r.ResolvedPaths))
		for _, tp := range r.ResolvedPaths {
			targets = append(targets, buildTarget(tp))
		}
		out.SendRules = append(out.SendRules, rpc.BusFilterRule{
			Message:    r.Message,
			Allowed:    r.Allowed,
			TargetAll:  r.ToAll,
			TargetNone: r.ToNone,
			Targets:    targets,
			Tags:       cloneTagValueMap(r.OutboundTagMap),
		})
	}

	for _, msg := range slices.Sorted(maps.Keys(f.ReceiveRules)) {
		r := f.ReceiveRules[msg]
		if r == nil {
			continue
		}
		targets := make([]rpc.BusFilterTarget, 0, len(r.ResolvedPaths))
		for _, tp := range r.ResolvedPaths {
			targets = append(targets, buildTarget(tp))
		}
		out.ReceiveRules = append(out.ReceiveRules, rpc.BusFilterRule{
			Message:    r.Message,
			Allowed:    r.Allowed,
			TargetAll:  r.FromAll,
			TargetNone: r.FromNone,
			Targets:    targets,
			Tags:       cloneTagValueMap(r.InboundTagMap),
		})
	}

	return out
}

// Inspect returns the graph as plain inspection data ordered by
// (network-instance, address).
func (g *DeliveryGraph) Inspect() []PeerEdges {
	if g == nil {
		return nil
	}
	out := make([]PeerEdges, 0, len(g.order))
	for _, pk := range g.order {
		pd := g.peers[pk]
		entry := PeerEdges{
			Peer:            pk.addr,
			NetworkInstance: pk.instance,
			Name:            pd.name,
			Path:            pd.path,
			ParentPath:      pd.parentPath,
			Dynamic:         pd.dynamic,
			Processes:       make([]ProcessEdges, 0, len(pd.procs)),
		}
		for _, proc := range pd.procs {
			recvTokens := g.receiveTokensInInstance(pk.instance, pk.addr, proc.name)
			origins := g.tokenOriginsForProcess(proc, recvTokens)
			entry.Processes = append(entry.Processes, ProcessEdges{
				Process: proc.name,
				Path:    proc.path,
				Receive: recvTokens,
				Send:    slices.Clone(proc.send),
				Origin:  proc.origin.String(),
				Origins: origins,
			})
		}
		out = append(out, entry)
	}
	return out
}

func (g *DeliveryGraph) tokenOriginsForProcess(proc processDelivery, recvTokens []string) map[string]string {
	total := len(recvTokens) + len(proc.send)
	if total == 0 {
		return nil
	}
	origins := make(map[string]string, total)
	for _, tok := range recvTokens {
		origin := proc.origin
		if evType, _, ok := events.SplitTypeToken(g.namespace, tok); ok {
			if o, found := proc.recvOrigins[events.LookupEventTypeID(evType)]; found {
				origin = o
			}
		}
		origins[tok] = origin.String()
	}
	for _, tok := range proc.send {
		origin := proc.origin
		if o, found := proc.sendOrigins[tok]; found {
			origin = o
		}
		origins[tok] = origin.String()
	}
	return origins
}

type regEdgeGroupKey struct {
	senderPath string
	message    string
}

type regEdgeGroup struct {
	senderPath     string
	senderEndpoint string
	senderGroup    string
	message        string
	source         string
	destinations   []string
	tags           map[string][]string
	single         *DeliveryEdge
}

// InspectEdges returns the multi-namespace, origin-annotated delivery edges
// compiled in g, deduplicated per registered rule ("one registration, one
// line"). Dynamic participants carry their admitting container path in
// SenderGroup or ReceiverGroup; static participants leave those fields empty.
func (g *DeliveryGraph) InspectEdges() []DeliveryEdge {
	if g == nil {
		return []DeliveryEdge{}
	}
	if g.compiled == nil {
		return []DeliveryEdge{}
	}

	compiledEdges := g.compiled.Edges()
	if len(compiledEdges) == 0 {
		return []DeliveryEdge{}
	}

	out := make([]DeliveryEdge, 0, len(compiledEdges))
	regGroups := make(map[regEdgeGroupKey]*regEdgeGroup)
	var regGroupOrder []regEdgeGroupKey

	for i := range compiledEdges {
		ce := &compiledEdges[i]
		sFilter := g.compiled.Filter(ce.SenderPath)
		rFilter := g.compiled.Filter(ce.ReceiverPath)

		senderEP := ""
		if sFilter != nil {
			senderEP = sFilter.EndpointName
		}
		recvEP := ce.ReceiverEndpoint
		if recvEP == "" && rFilter != nil {
			recvEP = rFilter.EndpointName
		}
		senderGroup := g.dynamicGroupByPath[ce.SenderPath]
		recvGroup := g.dynamicGroupByPath[ce.ReceiverPath]

		var sendRule *BusCompiledSendRule
		if sFilter != nil {
			sendRule = sFilter.SendRules[ce.Message]
		}
		var recvRule *BusCompiledReceiveRule
		if rFilter != nil {
			recvRule = rFilter.ReceiveRules[ce.Message]
		}

		source := compiledEdgeSource(ce, sFilter, sendRule, rFilter, recvRule)
		tags := compiledEdgeTags(sendRule, recvRule)

		// Collapse registered multi-destination sends from endpoints (or to
		// non-endpoint participants) into one row ("one registration, one line").
		if ce.Origin == BusOriginRegistered && ce.SenderPath != "" && (recvEP == "" || senderEP != "") && sendRule != nil && sendRule.ToOrigin.Origin == BusOriginRegistered {
			key := regEdgeGroupKey{senderPath: ce.SenderPath, message: ce.Message}
			grp, exists := regGroups[key]
			if exists {
				grp.single = nil
				if !slices.Contains(grp.destinations, ce.ReceiverPath) {
					grp.destinations = append(grp.destinations, ce.ReceiverPath)
				}
			} else {
				edgeCopy := DeliveryEdge{
					SenderPath:       ce.SenderPath,
					SenderEndpoint:   senderEP,
					SenderGroup:      senderGroup,
					ReceiverPath:     ce.ReceiverPath,
					ReceiverEndpoint: recvEP,
					ReceiverGroup:    recvGroup,
					Message:          ce.Message,
					Origin:           ce.Origin.String(),
					Source:           source,
					Destinations:     []string{ce.ReceiverPath},
					Tags:             tags,
				}
				grp = &regEdgeGroup{
					senderPath:     ce.SenderPath,
					senderEndpoint: senderEP,
					senderGroup:    senderGroup,
					message:        ce.Message,
					source:         registrationSourceLabel(sFilter, ce.SenderPath),
					destinations:   []string{ce.ReceiverPath},
					tags:           tags,
					single:         &edgeCopy,
				}
				regGroups[key] = grp
				regGroupOrder = append(regGroupOrder, key)
			}
			continue
		}

		var dests []string
		if ce.ReceiverPath != "" && ce.Origin != BusOriginDormant {
			dests = []string{ce.ReceiverPath}
		}
		out = append(out, DeliveryEdge{
			SenderPath:       ce.SenderPath,
			SenderEndpoint:   senderEP,
			SenderGroup:      senderGroup,
			ReceiverPath:     ce.ReceiverPath,
			ReceiverEndpoint: recvEP,
			ReceiverGroup:    recvGroup,
			Message:          ce.Message,
			Origin:           ce.Origin.String(),
			Source:           source,
			Destinations:     dests,
			Tags:             tags,
		})
	}

	for _, key := range regGroupOrder {
		grp := regGroups[key]
		if grp.single != nil {
			out = append(out, *grp.single)
			continue
		}
		slices.Sort(grp.destinations)
		out = append(out, DeliveryEdge{
			SenderPath:     grp.senderPath,
			SenderEndpoint: grp.senderEndpoint,
			SenderGroup:    grp.senderGroup,
			Message:        grp.message,
			Origin:         BusOriginRegistered.String(),
			Source:         grp.source,
			Destinations:   grp.destinations,
			Tags:           grp.tags,
		})
	}

	slices.SortFunc(out, compareDeliveryEdges)
	return out
}

func compareDeliveryEdges(a, b DeliveryEdge) int {
	if a.SenderPath != b.SenderPath {
		return strings.Compare(a.SenderPath, b.SenderPath)
	}
	if a.ReceiverPath != b.ReceiverPath {
		return strings.Compare(a.ReceiverPath, b.ReceiverPath)
	}
	if a.Message != b.Message {
		return strings.Compare(a.Message, b.Message)
	}
	if a.Origin != b.Origin {
		return strings.Compare(a.Origin, b.Origin)
	}
	return strings.Compare(a.Source, b.Source)
}

func registrationSourceLabel(f *CompiledParticipantFilter, fallbackPath string) string {
	label := fallbackPath
	if f != nil {
		if f.EndpointName != "" {
			label = f.EndpointName
		} else if f.Path != "" {
			label = f.Path
		}
	}
	if label == "" {
		return "registration"
	}
	return "registration of " + label
}

func compiledEdgeSource(
	ce *BusCompiledEdge,
	sFilter *CompiledParticipantFilter,
	sendRule *BusCompiledSendRule,
	rFilter *CompiledParticipantFilter,
	recvRule *BusCompiledReceiveRule,
) string {
	switch ce.Origin {
	case BusOriginDormant:
		if ce.TagSummary != "" {
			if ce.SenderPath == "" {
				return enrichDormantReason(ce.Message, ce.TagSummary)
			}
			return ce.TagSummary
		}
		return enrichDormantReason(ce.Message, "no active sender")
	case BusOriginRequired:
		if src := firstSourceWithOrigin(BusOriginRequired, sendRule, recvRule); src != "" {
			return src
		}
		if rFilter != nil && rFilter.EndpointName != "" {
			return "feature requirement for " + rFilter.EndpointName
		}
		if sFilter != nil && sFilter.EndpointName != "" {
			return "feature requirement for " + sFilter.EndpointName
		}
		return "feature requirement"
	case BusOriginWritten:
		if src := firstSourceWithOrigin(BusOriginWritten, sendRule, recvRule); src != "" {
			return src
		}
		return ce.SenderPath
	case BusOriginInherited:
		if src := firstSourceWithOrigin(BusOriginInherited, sendRule, recvRule); src != "" {
			return "inherited from " + src
		}
		if ce.ParentPath != "" {
			return "inherited from " + ce.ParentPath
		}
		return "inherited"
	case BusOriginRegistered:
		if rFilter != nil && rFilter.EndpointName != "" {
			return registrationSourceLabel(rFilter, ce.ReceiverPath)
		}
		return registrationSourceLabel(sFilter, ce.SenderPath)
	default:
		panic("BUG: server: invalid BusEdgeOrigin value")
	}
}

func firstSourceWithOrigin(want BusEdgeOrigin, sendRule *BusCompiledSendRule, recvRule *BusCompiledReceiveRule) string {
	if sendRule != nil {
		if sendRule.ToOrigin.Origin == want && len(sendRule.ToOrigin.Sources) > 0 {
			return textbuf.Join(sendRule.ToOrigin.Sources, ", ")
		}
		if sendRule.AllowOrigin.Origin == want && len(sendRule.AllowOrigin.Sources) > 0 {
			return textbuf.Join(sendRule.AllowOrigin.Sources, ", ")
		}
		for _, tagName := range slices.Sorted(maps.Keys(sendRule.TagOrigins)) {
			orig := sendRule.TagOrigins[tagName]
			if orig.Origin == want && len(orig.Sources) > 0 {
				return textbuf.Join(orig.Sources, ", ")
			}
		}
	}
	if recvRule != nil {
		if recvRule.FromOrigin.Origin == want && len(recvRule.FromOrigin.Sources) > 0 {
			return textbuf.Join(recvRule.FromOrigin.Sources, ", ")
		}
		if recvRule.AllowOrigin.Origin == want && len(recvRule.AllowOrigin.Sources) > 0 {
			return textbuf.Join(recvRule.AllowOrigin.Sources, ", ")
		}
		for _, tagName := range slices.Sorted(maps.Keys(recvRule.TagOrigins)) {
			orig := recvRule.TagOrigins[tagName]
			if orig.Origin == want && len(orig.Sources) > 0 {
				return textbuf.Join(orig.Sources, ", ")
			}
		}
	}
	return ""
}

func compiledEdgeTags(sendRule *BusCompiledSendRule, recvRule *BusCompiledReceiveRule) map[string][]string {
	if recvRule != nil && len(recvRule.InboundTagMap) > 0 {
		return cloneTagValueMap(recvRule.InboundTagMap)
	}
	if sendRule != nil && len(sendRule.OutboundTagMap) > 0 {
		return cloneTagValueMap(sendRule.OutboundTagMap)
	}
	return nil
}

// receiveTokensInInstance reads the event types indexed for one endpoint on one
// (instance, address) back out of the index, formatted as operator tokens.
func (g *DeliveryGraph) receiveTokensInInstance(instance, peerAddr, processName string) []string {
	norm := normalizePeerInstance(instance)
	pd := g.peers[peerKey{instance: norm, addr: peerAddr}]
	type nsET struct {
		ns events.NamespaceID
		et events.EventTypeID
	}
	seen := make(map[nsET]struct{}, len(pd.receive))
	var out []string
	for k := range pd.receive {
		pair := nsET{ns: k.ns, et: k.et}
		if _, done := seen[pair]; done {
			continue
		}
		seen[pair] = struct{}{}
		hasRec := slices.Contains(g.ReceiversInInstance(norm, k.ns, k.et, events.DirReceived, peerAddr), processName)
		hasSent := slices.Contains(g.ReceiversInInstance(norm, k.ns, k.et, events.DirSent, peerAddr), processName)
		hasAny := slices.Contains(g.ReceiversInInstance(norm, k.ns, k.et, events.DirUnspecified, peerAddr), processName)
		if !hasRec && !hasSent && !hasAny {
			continue
		}
		dir := events.DirUnspecified
		switch {
		case hasRec && hasSent:
			dir = events.DirBoth
		case hasRec:
			dir = events.DirReceived
		case hasSent:
			dir = events.DirSent
		}
		out = append(out, events.DirectionToken(k.et.String(), dir))
	}
	slices.Sort(out)
	return out
}

// Len returns the number of addresses indexed in g.
func (g *DeliveryGraph) Len() int {
	if g == nil {
		return 0
	}
	return len(g.order)
}

// SetBusConfig stores the parsed central bus configuration on s for subsequent
// delivery-graph compilations. Safe for concurrent use.
func (s *Server) SetBusConfig(cfg plugin.BusConfig) {
	cloned := cfg.Clone()
	s.busConfig.Store(&cloned)
	s.appliedGen.Add(1)
}

// SetBusConfigTree publishes the active (or in-flight reload) config tree for
// delivery-graph singleton-participant bus block extraction. Keeping a lock-free
// atomic snapshot on Server avoids calling back into s.reactor.GetConfigTree()
// while the reactor holds r.mu during publishDeliveryGraphLocked.
func (s *Server) SetBusConfigTree(tree map[string]any) {
	if tree == nil {
		s.busConfigTree.Store(nil)
		s.appliedGen.Add(1)
		return
	}
	t := tree
	s.busConfigTree.Store(&t)
	s.appliedGen.Add(1)
}

// currentBusConfigTree returns the atomic config-tree snapshot governing
// delivery-graph singleton-participant bus block extraction, or nil when none
// has been published via SetBusConfigTree. It never calls back into
// s.reactor.GetConfigTree() so delivery-graph rebuilds during startup, reload,
// and reactor callbacks stay lock-order independent.
func (s *Server) currentBusConfigTree() map[string]any {
	if p := s.busConfigTree.Load(); p != nil {
		return *p
	}
	return nil
}

// BusConfig returns the stored central bus configuration (empty if unset).
// Safe for concurrent use.
func (s *Server) BusConfig() plugin.BusConfig {
	if p := s.busConfig.Load(); p != nil {
		return p.Clone()
	}
	return plugin.BusConfig{}
}

// DeliveryGraph returns the current compiled delivery index. Never nil: before
// the first publication it returns the empty graph, which feeds nobody.
func (s *Server) DeliveryGraph() *DeliveryGraph {
	if g := s.deliveryGraph.Load(); g != nil {
		return g
	}
	return emptyDeliveryGraph
}

// PeerProcessEdges returns the resolved ProcessEdges for one peer address in
// the default network instance, matching the entries Inspect produces. Returns
// nil if g is nil or peerAddr is absent.
func (g *DeliveryGraph) PeerProcessEdges(peerAddr string) []ProcessEdges {
	return g.PeerProcessEdgesInInstance("", peerAddr)
}

// PeerProcessEdgesInInstance returns the resolved ProcessEdges for
// (instance, peerAddr), matching the entries Inspect produces. Returns nil if g
// is nil or (instance, peerAddr) is absent.
func (g *DeliveryGraph) PeerProcessEdgesInInstance(instance, peerAddr string) []ProcessEdges {
	if g == nil {
		return nil
	}
	if peerAddr == "" {
		return nil
	}
	norm := normalizePeerInstance(instance)
	pd, ok := g.peers[peerKey{instance: norm, addr: peerAddr}]
	// refuse-by-default: guards DeliveryGraph.Inspect -- a peer absent from the graph snapshot has no resolved process edges.
	if !ok {
		return nil
	}
	out := make([]ProcessEdges, 0, len(pd.procs))
	for _, proc := range pd.procs {
		recvTokens := g.receiveTokensInInstance(norm, peerAddr, proc.name)
		origins := g.tokenOriginsForProcess(proc, recvTokens)
		out = append(out, ProcessEdges{
			Process: proc.name,
			Path:    proc.path,
			Receive: recvTokens,
			Send:    slices.Clone(proc.send),
			Origin:  proc.origin.String(),
			Origins: origins,
		})
	}
	return out
}

// PreviewDeliveryGraph compiles a candidate DeliveryGraph from s's current
// BusConfig, active/declared endpoints, and peers without publishing it.
func (s *Server) PreviewDeliveryGraph(namespace string, peers []DeliveryPeer) (*DeliveryGraph, error) {
	busCfg := s.BusConfig()
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	return BuildDeliveryGraph(namespace, peers, busCfg, endpoints)
}

// SetDeliveryGraph compiles the bus from s's stored BusConfig, active and
// declared endpoints, and peers, then atomically swaps the resulting
// DeliveryGraph into s.
func (s *Server) SetDeliveryGraph(namespace string, peers []DeliveryPeer) error {
	s.deliveryGraphMu.Lock()
	busCfg := s.BusConfig()
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	g, err := s.swapDeliveryGraphLocked(namespace, peers, busCfg, endpoints)
	s.deliveryGraphMu.Unlock()
	if err != nil {
		return err
	}
	s.publishDeliveryGraphPostSwap(namespace, g)
	return nil
}

// UpdateDeliveryGraph compiles and atomically publishes a new DeliveryGraph
// from s's stored BusConfig, active endpoints, and peers. Compilation errors
// are logged at WARN rather than swapping in a broken graph.
func (s *Server) UpdateDeliveryGraph(namespace string, peers []DeliveryPeer) {
	if err := s.SetDeliveryGraph(namespace, peers); err != nil {
		logger().Warn("delivery graph compilation failed; retaining previous index",
			"namespace", namespace, "err", err, "code", CodeDoctorPluginDeliveryDisagreement)
	}
}

// RefreshDeliveryGraph recompiles the bus delivery index from s's current
// BusConfig, active/configured endpoints, and retained participant set (even
// when no protocol participants have been published yet), swaps the new
// snapshot in atomically, and publishes the updated plugin command profiles.
func (s *Server) RefreshDeliveryGraph() {
	s.deliveryGraphMu.Lock()
	cur := s.DeliveryGraph()
	namespace := cur.namespace
	busCfg := s.BusConfig()
	endpoints := s.collectBusEndpointInputs(namespace, busCfg)
	g, err := s.swapDeliveryGraphLocked(namespace, cur.disseminationPeers, busCfg, endpoints)
	s.deliveryGraphMu.Unlock()
	if err != nil {
		logger().Warn("delivery graph compilation failed; retaining previous index",
			"namespace", namespace, "err", err, "code", CodeDoctorPluginDeliveryDisagreement)
		return
	}
	s.publishDeliveryGraphPostSwap(namespace, g)
}

// participantFilterPushTimeout is the threshold for reporting a slow live
// participant-filter callback. Its worker retains the correlated response.
const participantFilterPushTimeout = 5 * time.Second

// UpdateDeliveryGraphWithEndpoints compiles peers with explicit endpoint
// participant inputs and atomically swaps the resulting DeliveryGraph into s.
func (s *Server) UpdateDeliveryGraphWithEndpoints(
	namespace string,
	peers []DeliveryPeer,
	extraEndpoints []BusParticipantInput,
) error {
	s.deliveryGraphMu.Lock()
	g, err := s.swapDeliveryGraphLocked(namespace, peers, s.BusConfig(), extraEndpoints)
	s.deliveryGraphMu.Unlock()
	if err != nil {
		return err
	}
	s.publishDeliveryGraphPostSwap(namespace, g)
	return nil
}

// swapDeliveryGraphLocked builds and atomically installs a new DeliveryGraph.
// The caller MUST hold s.deliveryGraphMu so concurrent RefreshDeliveryGraph
// calls cannot overwrite a fresher peer set with an older snapshot.
func (s *Server) swapDeliveryGraphLocked(
	namespace string,
	peers []DeliveryPeer,
	busCfg plugin.BusConfig,
	extraEndpoints []BusParticipantInput,
) (*DeliveryGraph, error) {
	g, err := BuildDeliveryGraph(namespace, peers, busCfg, extraEndpoints)
	if err != nil {
		return nil, err
	}
	if prev := s.deliveryGraph.Swap(g); prev != nil {
		s.prevDeliveryGraph.Store(prev)
	}
	s.appliedGen.Add(1)
	return g, nil
}

// publishDeliveryGraphPostSwap runs lock-free post-swap publications after a
// new DeliveryGraph is installed.
func (s *Server) publishDeliveryGraphPostSwap(namespace string, g *DeliveryGraph) {
	publishPluginProfileServer(s)
	logger().Debug("delivery graph published", "namespace", namespace, "entries", g.Len())
	s.reconcileDelivery(nil)
	s.enqueueParticipantFilterPush()
}

func isIgnorableParticipantFilterError(err error) bool {
	if errors.Is(err, rpc.ErrMuxConnClosed) {
		return true
	}
	if errors.Is(err, rpc.ErrBridgeClosed) {
		return true
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	msg := err.Error()
	if strings.Contains(msg, "use of closed network connection") {
		return true
	}
	return strings.Contains(msg, "read/write on closed pipe")
}

// collectBusEndpointInputs collects BusParticipantInput entries for all active
// processes, configured endpoints, and bus > endpoint entries known to s.
func (s *Server) collectBusEndpointInputs(namespace string, busCfg plugin.BusConfig) []BusParticipantInput {
	return s.busEndpointInputs(namespace, busCfg, nil)
}

// bootSchemas is supplied only by Stage 1 validation of the initial config.
// Read it alongside the live registration for each current process lifetime.
func (s *Server) busEndpointInputs(namespace string, busCfg plugin.BusConfig, bootSchemas *[]busTagSource) []BusParticipantInput {
	return s.busEndpointInputsWithTree(namespace, busCfg, s.currentBusConfigTree(), bootSchemas)
}

func (s *Server) busEndpointInputsWithTree(namespace string, busCfg plugin.BusConfig, cfgTree map[string]any, bootSchemas *[]busTagSource) []BusParticipantInput {
	seen := make(map[string]bool)
	var out []BusParticipantInput

	addEndpoint := func(epName, regName, networkInstance string, liveReg *plugin.PluginRegistration) {
		if epName == "" {
			return
		}
		if seen[epName] {
			return
		}
		seen[epName] = true
		if regName == namespace && epName == namespace {
			return
		}
		var compiled *registry.Registration
		if regName != "" {
			compiled = registry.LookupWithoutYANG(regName)
		}
		// A plugin that declares several participant nodes hosts them: its
		// configured entries are the participants, supplied by the graph it
		// publishes, and it is no endpoint itself. Its declaration decides
		// that, never the graph's namespace alone: the namespace stays empty
		// until the host's first publication, which its own Stage 2 configure
		// triggers, so an endpoint compiled before then would hand the host a
		// scope that the published graph no longer holds.
		if compiled != nil && epName == regName && hostsParticipants(compiled.ParticipantNodes) {
			return
		}
		// An external plugin declares its nodes at Stage 1, so its live
		// registration decides the same for it.
		if compiled == nil && liveReg != nil && hostsParticipants(liveReg.ParticipantNodes) {
			return
		}
		if regName == "" && (liveReg == nil || (!liveReg.Done && len(liveReg.Sends) == 0 && len(liveReg.Receives) == 0 && !liveReg.WantsValidateOpen)) {
			// External endpoint whose Stage 1 registration has not arrived yet:
			// NewProcess initializes an empty PluginRegistration (Done=false),
			// so wait until Stage 1 completes or declarations are populated.
			return
		}

		var sends []rpc.MessageSendDecl
		var receives []rpc.MessageReceiveDecl
		var dissemination []rpc.DisseminationDecl
		var claims []string
		var singletonPath string

		if liveReg != nil && (len(liveReg.Sends) > 0 || len(liveReg.Receives) > 0) {
			sends = liveReg.Sends
			receives = liveReg.Receives
		}
		if liveReg != nil && (liveReg.Done || len(liveReg.Dissemination) > 0 || len(liveReg.Claims) > 0) {
			dissemination = liveReg.Dissemination
			claims = liveReg.Claims
		} else if compiled != nil {
			dissemination = compiled.Dissemination
			claims = compiled.Claims
		}
		if compiled != nil {
			if len(sends) == 0 && len(receives) == 0 {
				sends = compiled.Sends
				receives = compiled.Receives
			}
			if compiled.Name != namespace {
				singletonPath = singletonParticipantPath(compiled.ParticipantNodes)
			}
		}
		if liveReg != nil && liveReg.WantsValidateOpen && namespace != "" {
			stateMsg := namespace + ":state"
			hasState := slices.ContainsFunc(receives, func(d rpc.MessageReceiveDecl) bool {
				return d.Message == stateMsg
			})
			if !hasState {
				receives = append(slices.Clone(receives), rpc.MessageReceiveDecl{Message: stateMsg})
			}
		}

		epPath := plugin.EndpointPath(epName)
		canonicalPath := epPath
		var secondary []string
		var ownBlock plugin.BusBlock
		var ownOrigin BusEdgeOrigin
		var ownSource string
		if singletonPath != "" {
			if singletonPath != epPath {
				canonicalPath = singletonPath
				secondary = []string{epPath}
			}
			ownBlock, ownSource = extractSingletonBusBlock(cfgTree, singletonPath)
			if !ownBlock.IsEmpty() {
				ownOrigin = BusOriginWritten
			}
		}

		out = append(out, BusParticipantInput{
			Path:                  canonicalPath,
			EndpointName:          epName,
			NetworkInstance:       normalizePeerInstance(networkInstance),
			SecondaryPaths:        secondary,
			Sends:                 sends,
			Receives:              receives,
			OwnBlock:              ownBlock,
			OwnOrigin:             ownOrigin,
			OwnSource:             ownSource,
			Dissemination:         dissemination,
			Claims:                claims,
			DisseminationExplicit: true,
		})
	}

	if pm := s.procManager.Load(); pm != nil {
		for _, proc := range pm.AllProcesses() {
			if bootSchemas == nil {
				addEndpoint(proc.Name(), proc.RegistrationName(), proc.NetworkInstance(), proc.Registration())
				continue
			}
			reg, held := proc.BootBusRegistration()
			if len(held) != 0 {
				*bootSchemas = append(*bootSchemas, busTagSource{path: plugin.EndpointPath(proc.Name()), sends: held})
			}
			addEndpoint(proc.Name(), proc.RegistrationName(), proc.NetworkInstance(), reg)
		}
	}

	if s.config != nil {
		for i := range s.config.Plugins {
			pc := &s.config.Plugins[i]
			addEndpoint(pc.Name, pc.CompiledIdentity(), pc.NetworkInstance, nil)
		}
	}

	for _, epName := range slices.Sorted(maps.Keys(busCfg.Endpoints)) {
		regName := ""
		// Only endpoints absent from pm and s.config reach here. Never infer a
		// compiled registration when cfgTree declares the endpoint as external
		// (AC-13, R-4).
		if !isExternalBusEndpointInTree(cfgTree, epName) && registry.LookupWithoutYANG(epName) != nil {
			regName = epName
		}
		addEndpoint(epName, regName, busEndpointNetworkInstanceInTree(cfgTree, epName), nil)
	}

	return out
}

func busEndpointNetworkInstanceInTree(cfgTree map[string]any, epName string) string {
	if len(cfgTree) == 0 {
		return ""
	}
	if busMap, ok := cfgTree[configSectionBus].(map[string]any); ok {
		if endpoints, ok := busMap["endpoint"].(map[string]any); ok {
			if epMap, ok := endpoints[epName].(map[string]any); ok {
				if inst, ok := epMap[wireKeyNetworkInstance].(string); ok {
					return normalizePeerInstance(inst)
				}
			}
		}
	}
	return ""
}

func isExternalBusEndpointInTree(cfgTree map[string]any, epName string) bool {
	if len(cfgTree) == 0 {
		return false
	}
	busMap, ok := cfgTree[configSectionBus].(map[string]any)
	if !ok {
		return false
	}
	endpoints, ok := busMap["endpoint"].(map[string]any)
	if !ok {
		return false
	}
	epMap, ok := endpoints[epName].(map[string]any)
	if !ok {
		return false
	}
	_, hasExternal := epMap["external"]
	return hasExternal
}

// hostsParticipants reports whether nodes declare participants other than the
// plugin itself: nodes are declared, and they do not name one singleton path.
func hostsParticipants(nodes []rpc.ParticipantNodeDecl) bool {
	if len(nodes) == 0 {
		return false
	}
	return singletonParticipantPath(nodes) == ""
}

func singletonParticipantPath(nodes []rpc.ParticipantNodeDecl) string {
	if len(nodes) != 1 {
		return ""
	}
	if nodes[0].SchemaPath == "" {
		return ""
	}
	trimmed := strings.TrimPrefix(nodes[0].SchemaPath, "/")
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "/")
	segs := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		if _, local, ok := strings.Cut(part, ":"); ok {
			segs = append(segs, local)
		} else {
			segs = append(segs, part)
		}
	}
	if len(segs) == 0 {
		return ""
	}
	return "/" + textbuf.Join(segs, "/")
}

// extractSingletonBusBlock reads the optional `bus` container nested under a
// singleton participant's canonical config path (e.g. "/bgp/route-server" ->
// bgp > route-server > bus) from cfgTree.
func extractSingletonBusBlock(cfgTree map[string]any, singletonPath string) (plugin.BusBlock, string) {
	if len(cfgTree) == 0 {
		return plugin.BusBlock{}, ""
	}
	if singletonPath == "" {
		return plugin.BusBlock{}, ""
	}
	trimmed := strings.TrimPrefix(singletonPath, "/")
	if trimmed == "" {
		return plugin.BusBlock{}, ""
	}
	cur := cfgTree
	for seg := range strings.SplitSeq(trimmed, "/") {
		if seg == "" {
			continue
		}
		next, ok := cur[seg].(map[string]any)
		if !ok {
			return plugin.BusBlock{}, ""
		}
		cur = next
	}
	busMap, ok := cur[configSectionBus].(map[string]any)
	if !ok {
		return plugin.BusBlock{}, ""
	}
	source := singletonPath + " > bus"
	parsed, err := plugin.ParseBusBlockFromMap(busMap, source)
	if err != nil {
		logger().Warn("failed to parse singleton participant bus block",
			"path", singletonPath, "err", err, "code", CodeDoctorPluginDeliveryDisagreement)
		return plugin.BusBlock{}, ""
	}
	return parsed, source
}

// DiscardRuntimeSubscriptions drops every live `subscribe` override.
func (s *Server) DiscardRuntimeSubscriptions() {
	if s.subscriptions == nil {
		return
	}
	s.subscriptions.clearRuntimeOverrides()
}

// procPermittedForInstance reports whether proc may receive an event belonging
// to normalized instance ("" = default, non-empty = named VRF). Unpinned
// processes accept all instances; VRF-pinned external processes accept only
// their pinned VRF.
func procPermittedForInstance(proc *process.Process, normInstance string) bool {
	if proc == nil {
		return false
	}
	pin := normalizePeerInstance(proc.NetworkInstance())
	if pin == "" {
		return true
	}
	return pin == normInstance
}

// PeerScopedProcs returns the processes that take delivery of one scoped event
// in the default network instance: the intersection of the process's live
// subscription and the compiled DeliveryGraph receivers for peerAddr.
func (s *Server) PeerScopedProcs(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string) []*process.Process {
	return s.PeerScopedProcsInInstance("", ns, et, dir, peerAddr, peerName)
}

// PeerScopedProcsInInstance returns the processes that take delivery of one
// scoped event in instance: the intersection of the process's live subscription,
// the compiled DeliveryGraph receivers for (instance, peerAddr), and endpoint
// VRF pinning. Allocates nothing beyond getMatching.
func (s *Server) PeerScopedProcsInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string) []*process.Process {
	if s.subscriptions == nil {
		return nil
	}
	procs := s.subscriptions.getMatching(ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return procs
	}
	norm := normalizePeerInstance(instance)
	granted := s.DeliveryGraph().ReceiversInInstance(norm, ns, et, dir, peerAddr)
	if len(granted) == 0 {
		return nil
	}
	kept := procs[:0]
	for _, proc := range procs {
		if !procPermittedForInstance(proc, norm) {
			continue
		}
		if slices.Contains(granted, proc.Name()) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// PeerScopedProcsNamed returns the subset of PeerScopedProcs whose endpoint
// name appears in names in the default network instance.
func (s *Server) PeerScopedProcsNamed(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	return s.PeerScopedProcsNamedInInstance("", ns, et, dir, peerAddr, peerName, names)
}

// PeerScopedProcsNamedInInstance returns the subset of PeerScopedProcsInInstance
// whose endpoint name appears in names. Every scoped lifecycle delivery passes
// through the compiled bus filter with no bypass.
func (s *Server) PeerScopedProcsNamedInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	if len(names) == 0 {
		return nil
	}
	procs := s.PeerScopedProcsInInstance(instance, ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return nil
	}
	kept := procs[:0]
	for _, proc := range procs {
		if slices.Contains(names, proc.Name()) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// PeerDeclaresSend reports whether the peer participant at peerAddr in the
// default network instance declares sending (ns, et) in its compiled bus filter.
func (g *DeliveryGraph) PeerDeclaresSend(peerAddr string, ns events.NamespaceID, et events.EventTypeID) bool {
	return g.PeerDeclaresSendInInstance("", peerAddr, ns, et)
}

// PeerDeclaresSendInInstance reports whether (instance, peerAddr) declares
// sending (ns, et) in its compiled bus filter. When the peer is unknown or the
// graph carries no compiled bus, it returns true so callers stay on the
// fail-closed PeerScopedProcs path.
func (g *DeliveryGraph) PeerDeclaresSendInInstance(instance, peerAddr string, ns events.NamespaceID, et events.EventTypeID) bool {
	if g == nil {
		return true
	}
	if g.compiled == nil {
		return true
	}
	pd, ok := g.peers[peerKey{instance: normalizePeerInstance(instance), addr: peerAddr}]
	// refuse-by-default: guards Server.BroadcastEvent -- an unknown peer stays on the fail-closed PeerScopedProcs path.
	if !ok {
		return true
	}
	f := g.compiled.Filter(pd.path)
	if f == nil {
		return true
	}
	_, declared := f.SendRules[ns.String()+":"+et.String()]
	return declared
}

// EndpointAcceptsFrom reports whether endpointName's compiled inbound receive
// filter in g permits receiving (ns, et) from peerAddr in the default instance.
func (g *DeliveryGraph) EndpointAcceptsFrom(peerAddr, endpointName string, ns events.NamespaceID, et events.EventTypeID) bool {
	return g.EndpointAcceptsFromInInstance("", peerAddr, endpointName, ns, et)
}

// EndpointAcceptsFromInInstance reports whether endpointName's compiled inbound
// receive filter in g permits receiving (ns, et) from (instance, peerAddr),
// respecting VRF pinning on endpointName.
func (g *DeliveryGraph) EndpointAcceptsFromInInstance(instance, peerAddr, endpointName string, ns events.NamespaceID, et events.EventTypeID) bool {
	if g == nil {
		return false
	}
	if g.compiled == nil {
		return false
	}
	if g.namespace == "" {
		return false
	}
	if ns != g.ns {
		return false
	}
	if endpointName == "" {
		return false
	}
	norm := normalizePeerInstance(instance)
	if !endpointPermittedForInstance(endpointName, norm, g.endpointPin) {
		return false
	}
	pd := g.peers[peerKey{instance: norm, addr: peerAddr}]
	if pd == nil {
		return false
	}
	epFilter := g.compiled.Filter(plugin.EndpointPath(endpointName))
	if epFilter == nil {
		for _, cand := range g.compiled.filters {
			if cand == nil {
				continue
			}
			if cand.EndpointName == endpointName {
				epFilter = cand
				break
			}
		}
	}
	if epFilter == nil {
		return false
	}
	var tb textbuf.Buffer
	msg := tb.Str(g.namespace).Byte(':').Str(et.String()).String()
	rule := epFilter.ReceiveRules[msg]
	if rule == nil {
		return false
	}
	if !rule.Allowed {
		return false
	}
	if rule.FromNone {
		return false
	}
	if rule.FromAll {
		return true
	}
	peerIdx, hasPeerIdx := g.compiled.pathToIdx[pd.path]
	peerFilter := g.compiled.Filter(pd.path)
	for _, pat := range rule.FromPaths {
		if hasPeerIdx {
			if resolvedIdx, ok := g.compiled.pathToIdx[pat]; ok && resolvedIdx == peerIdx {
				return true
			}
		}
		if plugin.PathCovers(pat, pd.path) {
			return true
		}
		if peerFilter != nil {
			for _, sp := range peerFilter.SecondaryPaths {
				if plugin.PathCovers(pat, sp) {
					return true
				}
			}
		}
		if pd.parentPath != "" && plugin.PathCovers(pat, pd.parentPath) {
			return true
		}
	}
	return false
}

// PeerScopedProcsBind returns the subset of subscribed processes in names
// admitted for peerAddr in the default network instance.
func (s *Server) PeerScopedProcsBind(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	return s.PeerScopedProcsBindInInstance("", ns, et, dir, peerAddr, peerName, names)
}

// PeerScopedProcsBindInInstance returns the subset of subscribed processes in
// names admitted either by the current compiled DeliveryGraph or (for
// pre-publish peer-attach delivery while the peer's new send block is staged)
// by the endpoint's own compiled receive filter for (instance, peerAddr).
func (s *Server) PeerScopedProcsBindInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	if s.subscriptions == nil {
		return nil
	}
	if len(names) == 0 {
		return nil
	}
	procs := s.subscriptions.getMatching(ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return nil
	}
	norm := normalizePeerInstance(instance)
	g := s.DeliveryGraph()
	granted := g.ReceiversInInstance(norm, ns, et, dir, peerAddr)
	var preview *DeliveryGraph
	previewLoaded := false
	kept := procs[:0]
	for _, proc := range procs {
		if !procPermittedForInstance(proc, norm) {
			continue
		}
		name := proc.Name()
		if !slices.Contains(names, name) {
			continue
		}
		if slices.Contains(granted, name) {
			kept = append(kept, proc)
			continue
		}
		if g.EndpointAcceptsFromInInstance(norm, peerAddr, name, ns, et) {
			kept = append(kept, proc)
			continue
		}
		if !previewLoaded {
			previewLoaded = true
			if cand, err := s.PreviewDeliveryGraph(g.namespace, g.disseminationPeers); err == nil {
				preview = cand
			}
		}
		if preview != nil && (slices.Contains(preview.ReceiversInInstance(norm, ns, et, dir, peerAddr), name) || preview.EndpointAcceptsFromInInstance(norm, peerAddr, name, ns, et)) {
			kept = append(kept, proc)
		}
	}
	return kept
}

// PeerScopedProcsUnbind returns the subset of subscribed processes in names
// admitted for peerAddr in the default network instance.
func (s *Server) PeerScopedProcsUnbind(ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	return s.PeerScopedProcsUnbindInInstance("", ns, et, dir, peerAddr, peerName, names)
}

// PeerScopedProcsUnbindInInstance returns the subset of subscribed processes in
// names admitted by either the current compiled DeliveryGraph or the
// immediately preceding DeliveryGraph for (instance, peerAddr).
func (s *Server) PeerScopedProcsUnbindInInstance(instance string, ns events.NamespaceID, et events.EventTypeID, dir events.Direction, peerAddr, peerName string, names []string) []*process.Process {
	if s.subscriptions == nil {
		return nil
	}
	if len(names) == 0 {
		return nil
	}
	procs := s.subscriptions.getMatching(ns, et, dir, peerAddr, peerName)
	if len(procs) == 0 {
		return nil
	}
	norm := normalizePeerInstance(instance)
	cur := s.DeliveryGraph().ReceiversInInstance(norm, ns, et, dir, peerAddr)
	var prev []string
	if pg := s.prevDeliveryGraph.Load(); pg != nil {
		prev = pg.ReceiversInInstance(norm, ns, et, dir, peerAddr)
	}
	kept := procs[:0]
	for _, proc := range procs {
		if !procPermittedForInstance(proc, norm) {
			continue
		}
		name := proc.Name()
		if !slices.Contains(names, name) {
			continue
		}
		if slices.Contains(cur, name) || slices.Contains(prev, name) {
			kept = append(kept, proc)
		}
	}
	return kept
}
