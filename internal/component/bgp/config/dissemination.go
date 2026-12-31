// Design: docs/architecture/api/architecture.md -- declared dissemination ownership over compiled bus filters
// Related: bus_requirements.go -- compiles the bus and runs all BGP feature requirements
// Related: bus_requirement_replay.go -- feedFixes, the editor lines that mend a bus list
// Related: peers.go -- the common validate, commit and startup peer walk
package bgpconfig

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// validateDisseminationOnGraph resolves dissemination declarations across all
// configured and auto-loaded compiled endpoints in busCtx, validates complete
// grants on the compiled DeliveryGraph, and records each peer's resolved
// DisseminationOwner.
func validateDisseminationOnGraph(settings []*reactor.PeerSettings, busCtx *bgpCompiledBusContext) error {
	var processes []busgraph.DisseminationProcess
	seen := make(map[string]bool)
	seenCompiled := make(map[string]bool)

	add := func(name string, identities []string) {
		if name == "" {
			return
		}
		if seen[name] {
			return
		}
		seen[name] = true
		for _, identity := range identities {
			row := registry.LookupWithoutYANG(identity)
			if row == nil {
				continue
			}
			seenCompiled[row.Name] = true
			if len(row.Dissemination) == 0 {
				continue
			}
			processes = append(processes, busgraph.DisseminationProcess{
				Name:              name,
				Claims:            row.Claims,
				ClaimSessionScope: slices.Clone(row.ClaimSessionScope),
				Declarations:      row.Dissemination,
			})
			return
		}
	}

	for i := range busCtx.endpoints {
		ep := &busCtx.endpoints[i]
		ids := plugin.RegistryNames(*ep)
		if id := ep.CompiledIdentity(); id != "" && !slices.Contains(ids, id) {
			ids = append([]string{id}, ids...)
		}
		add(ep.Name, ids)
	}
	if busCtx.compiled != nil {
		for _, pPath := range busCtx.compiled.Participants() {
			f := busCtx.compiled.Filter(pPath)
			if f == nil {
				continue
			}
			if f.EndpointName == "" {
				continue
			}
			if seen[f.EndpointName] {
				continue
			}
			if row := registry.LookupWithoutYANG(f.EndpointName); row != nil && !seenCompiled[row.Name] {
				add(f.EndpointName, []string{row.Name})
			}
		}
	}

	if err := busCtx.graph.ValidateDisseminationBindings(processes); err != nil {
		return withListFixes(busCtx, err)
	}
	for _, peer := range settings {
		addr := busCtx.peerToAddr[peer]
		owner, err := busCtx.graph.ResolveDisseminationOwner(addr, reactor.SelectedDisseminationRole, processes)
		if err != nil {
			return err
		}
		peer.DisseminationOwner = owner
	}
	return nil
}

// withListFixes returns err with the editor lines that mend the lists at fault,
// when err refuses a participant that keeps messages from an endpoint. The fix
// the graph gives names the endpoint's own allow lists, which changes nothing
// when the peer's list, or the endpoint's from list, keeps the messages back.
// Every other refusal, and one that no to, from or allow list causes, is
// returned as it is. Refusals of several participants are each mended this way.
func withListFixes(busCtx *bgpCompiledBusContext, err error) error {
	if several, ok := errors.AsType[*busgraph.DisseminationRefusals](err); ok {
		mended := make([]error, len(several.Refusals))
		for i, refusal := range several.Refusals {
			mended[i] = withListFixes(busCtx, refusal) // One level: a member is one refusal.
		}
		return &busgraph.DisseminationRefusals{Refusals: mended}
	}
	refused, ok := errors.AsType[*busgraph.DisseminationGrantError](err)
	if !ok {
		return err
	}
	endpointPath := endpointCanonicalPath(busCtx.compiled, refused.Endpoint)
	narrowedBy, fixes := feedFixes(busCtx, refused.ParticipantPath, refused.Endpoint, endpointPath, refused.Missing, nil)
	if len(fixes) == 0 {
		return err
	}
	var why textbuf.Buffer
	why.Str(refused.Refusal.Why()).Str(": [ ").Join(refused.Missing, " ").Str(" ] (narrowed by ").Join(narrowedBy, ", ").Byte(')')
	return opererr.New(refused.Refusal.Problem(), why.String(), textbuf.Join(fixes, "\n"))
}
