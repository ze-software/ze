// Design: docs/architecture/doctor-and-health-checks.md -- a source whose withdrawal bypassed RIB recovery.
// Related: recovery_owed.go -- recoveryOwedFor checks the selected command and source delivery graph.
package reactor

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
)

// recoveryOwnerFindings checks the current graph. A corrected bus grant clears
// the row immediately, even when no subsequent route has been withdrawn.
// The caller holds r.mu.
func (r *Reactor) recoveryOwnerFindings(rows []diagnostic.Diagnostic) []diagnostic.Diagnostic {
	var providerFix string
	for _, source := range r.peers {
		if !source.recoveryProviderMiss.Load() {
			continue
		}
		message := "BGP source " + source.addrString + " lost route recovery. "
		if r.api != nil {
			command := r.api.Dispatcher().Registry().Lookup(recoveryCommandName)
			if command != nil && command.Process != nil {
				name := command.Process.Name()
				graph := r.api.DeliveryGraph()
				recipients := graph.ReceiversInInstance(source.networkInstance(), events.LookupNamespaceID(bgpevents.Namespace),
					events.LookupEventTypeID(bgpevents.EventUpdate), events.DirReceived, source.addrString)
				if !slices.Contains(recipients, name) {
					rows = append(rows, liveDiagnostic(codeDoctorBGPRecoveryOwnerMissing, diagnostic.SeverityError,
						message+"The owner "+name+" cannot receive this source's UPDATEs.", recoveryGrantFix(graph, source, name)))
				}
				continue
			}
		}
		// The editor remedy is the same for every source without a live owner.
		if providerFix == "" {
			providerFix = r.recoveryProviderFix()
		}
		rows = append(rows, liveDiagnostic(codeDoctorBGPRecoveryOwnerMissing, diagnostic.SeverityError,
			message+"No endpoint owns "+recoveryCommandName+".", providerFix))
	}
	return rows
}

func (r *Reactor) recoveryProviderFix() string {
	const inspect = showSubsystemListCommand
	implementation, found := registry.UniqueSelectableCommandProvider(recoveryCommandName)
	if !found {
		return showPluginListCommand
	}
	busy := make(map[string]bool)
	if r.config != nil {
		for i := range r.config.Plugins {
			cfg := &r.config.Plugins[i]
			busy[cfg.Name] = true
			if cfg.CompiledIdentity() == implementation {
				return inspect
			}
		}
	}
	if r.api != nil {
		if pm := r.api.ProcessManager(); pm != nil {
			for _, proc := range pm.AllProcesses() {
				busy[proc.Name()] = true
				if proc.RegistrationName() == implementation {
					return inspect
				}
			}
		}
	}
	name := "rib"
	for n := 2; busy[name]; n++ {
		name = "rib-" + strconv.Itoa(n)
	}
	return "set bus endpoint " + name + " internal " + implementation
}

// recoveryRulePath selects the written bus-side or participant-side rule.
// An inherited rule is overridden only for this source or owner.
func recoveryRulePath(origin busgraph.BusRuleOrigin, fallback string) string {
	if origin.Origin == busgraph.BusOriginWritten {
		for _, src := range origin.Sources {
			if strings.HasPrefix(src, "bus > ") {
				return strings.ReplaceAll(src, " > ", " ")
			}
			if path, ok := strings.CutSuffix(src, " > bus"); ok && strings.HasPrefix(path, "/") {
				return strings.ReplaceAll(strings.TrimPrefix(path, "/"), "/", " ") + " bus"
			}
		}
	}
	return fallback
}

func recoveryTargetCovered(paths []string, target *busgraph.CompiledParticipantFilter) bool {
	if target == nil {
		return false
	}
	for _, path := range paths {
		if plugin.PathCovers(path, target.Path) {
			return true
		}
		if slices.ContainsFunc(target.SecondaryPaths, func(alias string) bool { return plugin.PathCovers(path, alias) }) {
			return true
		}
	}
	return false
}

// recoveryGrantFix inspects each side independently. Both sides can refuse
// the same path. Enter all returned edits in one transaction.
func recoveryGrantFix(graph *busgraph.DeliveryGraph, source *Peer, name string) string {
	const update = bgpevents.Namespace + ":" + bgpevents.EventUpdate
	const inspect = showSubsystemListCommand
	settings := source.settingsSnapshot()
	srcPath := graph.ParticipantPathForAddrInInstance(settings.NetworkInstance, source.addrString)
	epPath := plugin.EndpointPath(name)
	bus := graph.Compiled()
	src, dst := bus.Filter(srcPath), bus.Filter(epPath)
	peer := peerListenOwner(settings) + " bus"
	endpoint := "bus endpoint " + name
	var fixes []string
	if src != nil {
		if send := src.SendRules[update]; send != nil {
			if !send.Allowed {
				written := send.AllowOrigin.Origin == busgraph.BusOriginWritten
				fixes = append(fixes, grantListEdits(send.AllowOrigin, peer, " send allow", update, src.AllowedSendMessages, written, written && src.SendAllowNone)...)
			}
			if !send.ToAll && !recoveryTargetCovered(send.ToPaths, dst) {
				written := send.ToOrigin.MessageTargets && send.ToOrigin.Origin == busgraph.BusOriginWritten
				fixes = append(fixes, grantListEdits(send.ToOrigin, peer, " send message "+update+" to", epPath, send.ToPaths, written, written && send.ToNone)...)
			}
			if vals := send.OutboundTagMap[events.TagDirection]; len(vals) > 0 && !slices.Contains(vals, events.DirectionReceived) && !slices.Contains(vals, events.DirectionBoth) {
				tagOrigin := send.TagOrigins[events.TagDirection]
				if tagOrigin.Origin == busgraph.BusOriginRegistered {
					return inspect
				}
				written := tagOrigin.Origin == busgraph.BusOriginWritten
				fixes = append(fixes, grantListEdits(tagOrigin, peer, " send message "+update+" tag "+events.TagDirection+" value", events.DirectionReceived, vals, written, false)...)
			}
		}
	}
	if dst != nil {
		if recv := dst.ReceiveRules[update]; recv != nil {
			if !recv.Allowed {
				written := recv.AllowOrigin.Origin == busgraph.BusOriginWritten
				fixes = append(fixes, grantListEdits(recv.AllowOrigin, endpoint, " receive allow", update, dst.AllowedReceiveMessages, written, written && dst.ReceiveAllowNone)...)
			}
			if !recv.FromAll && !recoveryTargetCovered(recv.FromPaths, src) && srcPath != "" {
				written := recv.FromOrigin.MessageTargets && recv.FromOrigin.Origin == busgraph.BusOriginWritten
				fixes = append(fixes, grantListEdits(recv.FromOrigin, endpoint, " receive message "+update+" from", srcPath, recv.FromPaths, written, written && recv.FromNone)...)
			}
			if recv.Direction == events.DirSent {
				tagOrigin := recv.TagOrigins[events.TagDirection]
				if tagOrigin.Origin == busgraph.BusOriginRegistered {
					return inspect
				}
				written := tagOrigin.Origin == busgraph.BusOriginWritten
				fixes = append(fixes, grantListEdits(tagOrigin, endpoint, " receive message "+update+" tag "+events.TagDirection+" value", events.DirectionReceived, recv.InboundTagMap[events.TagDirection], written, false)...)
			}
		}
	}
	if len(fixes) == 0 {
		// No configured grant rejects the path. The process may lack its
		// receive declaration, register a sent-only direction filter, or have
		// narrowed its runtime subscription.
		return inspect
	}
	return strings.Join(fixes, "\n")
}
