// Design: docs/architecture/api/architecture.md -- complete compiled-bus dissemination validation.
// Related: dissemination.go -- the same immutable graph resolves effective owners.
package busgraph

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DisseminationGrantError refuses a participant that does not send an endpoint
// every message a dissemination role of that endpoint needs. It holds the facts
// of the refusal, so a caller that has the configuration can name the list that
// keeps the messages back. Refusal is the complete operator error. Its fix names
// the endpoint's own allow lists, because the graph does not say which end holds
// the narrower list. Immutable and safe for concurrent use.
type DisseminationGrantError struct {
	ParticipantPath string
	Endpoint        string
	Missing         []string // Such as "bgp:update". Empty when only a send permission is missing.
	Refusal         *opererr.Error
}

// Error answers the text of the refusal.
func (e *DisseminationGrantError) Error() string { return e.Refusal.Error() }

// Unwrap answers the refusal, so errors.As reaches the operator error.
func (e *DisseminationGrantError) Unwrap() error { return e.Refusal }

// DisseminationRefusals holds the refusals of a validation that refuses more
// than one participant, in configuration order. A caller that rewrites one
// refusal rewrites each and puts them in a new value. Immutable and safe for
// concurrent use.
type DisseminationRefusals struct {
	Refusals []error
}

// Error answers the text of the one operator error that names every refusal.
func (r *DisseminationRefusals) Error() string { return r.Unwrap().Error() }

// Unwrap answers one operator error with every problem, and each different
// reason and fix line once. Participants that one bus line keeps back share it.
func (r *DisseminationRefusals) Unwrap() error {
	var problems, whys, fixes []string
	add := func(lines []string, line string) []string {
		if slices.Contains(lines, line) {
			return lines
		}
		return append(lines, line)
	}
	for _, refusal := range r.Refusals {
		operator, ok := errors.AsType[*opererr.Error](refusal)
		if !ok {
			problems = add(problems, refusal.Error())
			continue
		}
		problems = add(problems, operator.Problem())
		whys = add(whys, operator.Why())
		for line := range strings.SplitSeq(operator.Fix(), "\n") {
			fixes = add(fixes, line)
		}
	}
	return opererr.New(textbuf.Join(problems, "; "), textbuf.Join(whys, "; "), textbuf.Join(fixes, "\n"))
}

// grantRefusal returns refusal with the messages of required that pd does not
// send process.
func (g *DeliveryGraph) grantRefusal(pd *peerDelivery, process string, required []string, refusal *opererr.Error) *DisseminationGrantError {
	var missing []string
	for i := range required {
		if !g.disseminationReceivePD(pd, process, required[i:i+1]) {
			missing = append(missing, required[i])
		}
	}
	return &DisseminationGrantError{
		ParticipantPath: pd.path,
		Endpoint:        process,
		Missing:         disseminationMessages(g.namespace, missing),
		Refusal:         refusal,
	}
}

// ValidateDisseminationBindings refuses partial transit configurations against
// the compiled bus filters. Source and destination grants MUST belong to one
// configured endpoint. A participant that does not send an endpoint all it needs
// is refused with a *DisseminationGrantError. Two or more refusals are answered
// together, as *DisseminationRefusals, so one validation names every participant
// to correct. The graph and declarations MUST remain immutable during this call.
func (g *DeliveryGraph) ValidateDisseminationBindings(processes []DisseminationProcess) error {
	var refusals []error
	for _, process := range processes {
		if err := registry.CheckDisseminationDeclarations(process.Name, process.Declarations); err != nil {
			return err
		}
		if err := registry.CheckDisseminationEvents(process.Name, process.Declarations); err != nil {
			return err
		}
		for _, declaration := range process.Declarations {
			if declaration.Namespace != g.namespace {
				continue
			}
			ordinary := !slices.Contains(process.Claims, declaration.Role)
			refusals = append(refusals, g.validateDisseminationProcess(process.Name, ordinary, process.ClaimSessionScope, &declaration)...)
			if len(refusals) > 0 {
				continue // An owner is resolved over complete grants only.
			}
			for _, pk := range g.order {
				if _, err := g.ResolveDisseminationOwnerInInstance(pk.instance, pk.addr, declaration.Role, processes); err != nil {
					return err
				}
			}
		}
	}
	switch len(refusals) {
	case 0:
		return nil
	case 1:
		return refusals[0]
	}
	return &DisseminationRefusals{Refusals: refusals}
}

// validateDisseminationProcess answers one refusal for each participant whose grants to
// process are incomplete for declaration, in configuration order.
func (g *DeliveryGraph) validateDisseminationProcess(process string, ordinary bool, scope []rpc.FilterSessionFact, declaration *rpc.DisseminationDecl) []error {
	var refusals []error
	for _, pk := range g.order {
		if !g.peerMatchesSessionFactsKey(pk, scope) {
			continue
		}
		if !g.peerHasProcessKey(pk, process) {
			continue
		}
		pd := g.peers[pk]
		name := pk.addr
		if pd.name != "" {
			name = pd.name
		}
		destination := false
		for _, required := range declaration.DestinationSend {
			if g.MaySendInInstance(pk.instance, pk.addr, process, required) {
				destination = true
				break
			}
		}
		if destination {
			fix := DisseminationBusFixLine(process, declaration.Namespace, declaration.DestinationReceive, declaration.DestinationSend)
			if !g.disseminationDestinationKey(pk, process, declaration) {
				if g.peerOptedOutOfProcessKey(pk, process) {
					continue
				}
				var problem textbuf.Buffer
				problem.Str("participant ").Quoted(name).Str(" endpoint ").Quoted(process).
					Str(" has incomplete destination grants for dissemination role ").Quoted(declaration.Role)
				refusals = append(refusals, g.grantRefusal(pd, process, declaration.DestinationReceive, opererr.New(
					problem.String(),
					"the compiled bus filter narrows destination messages required by this dissemination role",
					fix)))
				continue
			}
			if !g.disseminationSourceInInstance(pk.instance, process, declaration) {
				if ordinary && g.PeerRIBToDisabledAddrInInstance(pk.instance, pk.addr) {
					continue
				}
				sourceFix := DisseminationBusFixLine(process, declaration.Namespace, declaration.SourceReceive, nil)
				var problem textbuf.Buffer
				problem.Str("participant ").Quoted(name).Str(" destination endpoint ").Quoted(process).
					Str(" has no complete source on this same instance for dissemination role ").Quoted(declaration.Role)
				refusals = append(refusals, opererr.New(
					problem.String(),
					"dissemination requires at least one source feeding all declared source messages to the same endpoint",
					sourceFix))
			}
			continue
		}
		if !g.disseminationReceiveKey(pk, process, declaration.SourceReceive) {
			if g.peerOptedOutOfProcessKey(pk, process) {
				continue
			}
			if ordinary && g.PeerRIBToDisabledAddrInInstance(pk.instance, pk.addr) {
				continue
			}
			fix := DisseminationBusFixLine(process, declaration.Namespace, declaration.SourceReceive, nil)
			var problem textbuf.Buffer
			problem.Str("participant ").Quoted(name).Str(" endpoint ").Quoted(process).
				Str(" has incomplete source grants for dissemination role ").Quoted(declaration.Role)
			refusals = append(refusals, g.grantRefusal(pd, process, declaration.SourceReceive, opererr.New(
				problem.String(),
				"the compiled bus filter narrows source messages required by this dissemination role",
				fix)))
		}
	}
	for _, pk := range g.sourceOnlyOrder {
		pd := g.sourceOnlyPeers[pk]
		if pd == nil {
			continue
		}
		if !g.peerMatchesSessionFactsPD(pd, scope) {
			continue
		}
		if !slices.Contains(pd.allProcs, process) {
			continue
		}
		if !g.disseminationReceivePD(pd, process, declaration.SourceReceive) {
			if g.peerOptedOutOfProcessPD(pd, process) {
				continue
			}
			if ordinary && pd.ribToDisabled {
				continue
			}
			name := pk.addr
			if pd.name != "" {
				name = pd.name
			}
			fix := DisseminationBusFixLine(process, declaration.Namespace, declaration.SourceReceive, nil)
			var problem textbuf.Buffer
			problem.Str("participant ").Quoted(name).Str(" endpoint ").Quoted(process).
				Str(" has incomplete source grants for dissemination role ").Quoted(declaration.Role)
			refusals = append(refusals, g.grantRefusal(pd, process, declaration.SourceReceive, opererr.New(
				problem.String(),
				"the compiled bus filter narrows source messages required by this dissemination role",
				fix)))
		}
	}
	return refusals
}

// peerOptedOutOfProcessKey reports whether pk intentionally sends zero events
// to process via its own send > to restriction while process itself kept its
// full declared receive set.
func (g *DeliveryGraph) peerOptedOutOfProcessKey(pk peerKey, process string) bool {
	return g.peerOptedOutOfProcessPD(g.peers[pk], process)
}

func (g *DeliveryGraph) peerOptedOutOfProcessPD(pd *peerDelivery, process string) bool {
	if pd == nil {
		return false
	}
	for _, receivers := range pd.receive {
		if slices.Contains(receivers, process) {
			return false
		}
	}
	if g.compiled == nil {
		return false
	}
	peerFilter := g.compiled.Filter(pd.path)
	if peerFilter == nil {
		return false
	}
	if !peerFilter.SendAllowNone && !peerFilter.SendToNone && len(peerFilter.SendToPaths) == 0 {
		return false
	}
	procFilter := g.compiled.Filter(plugin.EndpointPath(process))
	if procFilter == nil {
		for _, cand := range g.compiled.filters {
			if cand != nil && cand.EndpointName == process {
				procFilter = cand
				break
			}
		}
	}
	if procFilter == nil {
		return false
	}
	return procFilter.ReceiveAllowAllDeclared && !procFilter.ReceiveFromNone && procFilter.ReceiveFromOrigin.Origin != BusOriginWritten
}

// disseminationMessages returns the bus message each declared receive token of
// namespace stands for, once each: update-sent is one direction of bgp:update.
func disseminationMessages(namespace string, tokens []string) []string {
	var messages []string
	for _, tok := range tokens {
		name, _, ok := events.SplitTypeToken(namespace, tok)
		if !ok {
			name = tok
		}
		var tb textbuf.Buffer
		msg := tb.Str(namespace).Byte(':').Str(name).String()
		if !slices.Contains(messages, msg) {
			messages = append(messages, msg)
		}
	}
	return messages
}

// DisseminationBusFixLine formats the completing bus > endpoint allow-list
// configuration fix for a dissemination grant refusal.
func DisseminationBusFixLine(process, namespace string, receive, send []string) string {
	recvMsgs := disseminationMessages(namespace, receive)
	var sendMsgs []string
	for _, tok := range send {
		var tb textbuf.Buffer
		msg := tb.Str(namespace).Byte(':').Str(tok).String()
		if !slices.Contains(sendMsgs, msg) {
			sendMsgs = append(sendMsgs, msg)
		}
	}

	var tb textbuf.Buffer
	tb.Str("bus { endpoint ").Str(process).Str(" { ")
	if len(recvMsgs) > 0 {
		tb.Str("receive { allow [ ").Join(recvMsgs, " ").Str(" ]; } ")
	}
	if len(sendMsgs) > 0 {
		tb.Str("send { allow [ ").Join(sendMsgs, " ").Str(" ]; } ")
	}
	tb.Str("} }")
	return tb.String()
}

// NewDisseminationGraph builds an immutable DeliveryGraph compiled from peers,
// busCfg, and extraEndpoints for offline config validation as well as runtime
// delivery.
func NewDisseminationGraph(
	namespace string,
	peers []DeliveryPeer,
	busCfg plugin.BusConfig,
	extraEndpoints []BusParticipantInput,
) (*DeliveryGraph, error) {
	return BuildDeliveryGraph(namespace, peers, busCfg, extraEndpoints)
}
