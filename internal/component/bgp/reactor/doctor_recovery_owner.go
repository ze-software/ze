// Design: docs/architecture/doctor-and-health-checks.md -- a source whose withdrawal bypassed RIB recovery.
// Related: recovery_owed.go -- recoveryOwedFor checks the selected command and source delivery graph.
package reactor

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
)

// recoveryOwnerFinding checks the current graph. A corrected bus grant clears
// the row immediately, even when no subsequent route has been withdrawn.
// The caller holds r.mu.
func (r *Reactor) recoveryOwnerFinding(source *Peer) (diagnostic.Diagnostic, bool) {
	message := "BGP source " + source.addrString + " lost route recovery. "
	if r.api != nil {
		command := r.api.Dispatcher().Registry().Lookup(recoveryCommandName)
		if command != nil && command.Process != nil {
			name := command.Process.Name()
			graph := r.api.DeliveryGraph()
			recipients := graph.Receivers(events.LookupNamespaceID(bgpevents.Namespace),
				events.LookupEventTypeID(bgpevents.EventUpdate), events.DirReceived, source.addrString)
			if slices.Contains(recipients, name) {
				return diagnostic.Diagnostic{}, false
			}
			return liveDiagnostic(codeDoctorBGPRecoveryOwnerMissing, diagnostic.SeverityError,
				message+"The owner "+name+" cannot receive this source's UPDATEs.", recoveryGrantFix(graph, source, name)), true
		}
	}
	return liveDiagnostic(codeDoctorBGPRecoveryOwnerMissing, diagnostic.SeverityError,
		message+"No endpoint owns "+recoveryCommandName+".", r.recoveryProviderFix()), true
}

func (r *Reactor) recoveryProviderFix() string {
	const inspect = "ze show plugin list"
	var implementation string
	// The live command is absent. Its compiled declaration can identify an
	// installable provider without starting it or choosing between providers.
	for _, reg := range registry.All() {
		if reg.HideFromSelection {
			continue
		}
		for _, command := range reg.Commands {
			if command.Name != recoveryCommandName {
				continue
			}
			if implementation != "" {
				return inspect
			}
			implementation = reg.Name
			break
		}
	}
	if implementation == "" {
		return inspect
	}
	busy := make(map[string]bool)
	if r.config != nil {
		for _, cfg := range r.config.Plugins {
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
func recoveryRulePath(origin pluginserver.BusRuleOrigin, fallback string) string {
	if origin.Origin == pluginserver.BusOriginWritten {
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

func recoveryTargetCovered(paths []string, target *pluginserver.CompiledParticipantFilter) bool {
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
func recoveryGrantFix(graph *pluginserver.DeliveryGraph, source *Peer, name string) string {
	const update = bgpevents.Namespace + ":" + bgpevents.EventUpdate
	srcPath := graph.ParticipantPathForAddr(source.addrString)
	epPath := plugin.EndpointPath(name)
	bus := graph.Compiled()
	src, dst := bus.Filter(srcPath), bus.Filter(epPath)
	settings := source.settingsSnapshot()
	peer := peerListenOwner(settings) + " bus"
	endpoint := "bus endpoint " + name
	var fixes []string
	if src != nil {
		if send := src.SendRules[update]; send != nil {
			if !send.Allowed {
				path := recoveryRulePath(send.AllowOrigin, peer) + " send allow"
				fixes = append(fixes, rsRelayListEdit(path, update, src.AllowedSendMessages, send.AllowOrigin.Origin == pluginserver.BusOriginWritten, src.SendAllowNone && send.AllowOrigin.Origin == pluginserver.BusOriginWritten))
			}
			if !send.ToAll && !recoveryTargetCovered(send.ToPaths, dst) {
				path := recoveryRulePath(send.ToOrigin, peer) + " send message " + update + " to"
				fixes = append(fixes, rsRelayListEdit(path, epPath, send.ToPaths, false, send.ToNone && !src.SendToNone && send.ToOrigin.Origin == pluginserver.BusOriginWritten))
			}
			if vals := send.OutboundTagMap[events.TagDirection]; len(vals) > 0 && !slices.Contains(vals, events.DirectionReceived) && !slices.Contains(vals, events.DirectionBoth) {
				path := recoveryRulePath(send.TagOrigins[events.TagDirection], peer)
				fixes = append(fixes, "set "+path+" send message "+update+" tag direction received")
			}
		}
	}
	if dst != nil {
		if recv := dst.ReceiveRules[update]; recv != nil {
			if !recv.Allowed {
				path := recoveryRulePath(recv.AllowOrigin, endpoint) + " receive allow"
				fixes = append(fixes, rsRelayListEdit(path, update, dst.AllowedReceiveMessages, recv.AllowOrigin.Origin == pluginserver.BusOriginWritten, dst.ReceiveAllowNone && recv.AllowOrigin.Origin == pluginserver.BusOriginWritten))
			}
			if !recv.FromAll && !recoveryTargetCovered(recv.FromPaths, src) && srcPath != "" {
				path := recoveryRulePath(recv.FromOrigin, endpoint) + " receive message " + update + " from"
				fixes = append(fixes, rsRelayListEdit(path, srcPath, recv.FromPaths, false, recv.FromNone && !dst.ReceiveFromNone && recv.FromOrigin.Origin == pluginserver.BusOriginWritten))
			}
			if recv.Direction == events.DirSent {
				path := recoveryRulePath(recv.TagOrigins[events.TagDirection], endpoint)
				fixes = append(fixes, "set "+path+" receive message "+update+" tag direction received")
			}
		}
	}
	if len(fixes) == 0 {
		// No configured grant rejects the path. The process may lack its
		// receive declaration or have narrowed its runtime subscription.
		return "ze show plugin list"
	}
	return strings.Join(fixes, "\n")
}
