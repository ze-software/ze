// Design: docs/architecture/doctor-and-health-checks.md -- live BGP listeners, kernel watches and peer resources.
package reactor

import (
	"math"
	"net"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type listenerFailure struct {
	cause string
	fix   string
	// waits says that the listener opens by itself once its address is usable
	// (awaitAddressLocked), so nothing was refused to the operator.
	waits bool
}

type watchRefreshFailure struct{ cause error }

func (r *Reactor) pruneBindFailuresInInstance(instance string) {
	failures := r.bindFailuresLocked(instance)
	if len(failures) == 0 {
		return
	}
	wanted := r.listenerSpecsInInstance(instance)
	for spec := range failures {
		if !slices.Contains(wanted, spec) {
			delete(failures, spec)
		}
	}
}

func liveDiagnostic(code string, severity diagnostic.Severity, message, fix string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: code, Severity: severity, Message: message, Fix: fix}
}

// liveReactorFindings runs under r.mu. Only declared, named listening endpoints
// need a socket. A stopped subscription and a failed table read have different remedies.
func (r *Reactor) liveReactorFindings() []diagnostic.Diagnostic {
	rows := r.pluginReadinessFindings()
	if r.listenersStarted && r.listener == nil {
		for _, spec := range r.allListenerSpecsLocked() {
			if _, listener, exists := r.listenerForAddressPortInInstance(spec.instance, spec.addr, spec.port); exists && listener.Running() {
				continue
			}
			endpoint := net.JoinHostPort(spec.addr.String(), strconv.Itoa(spec.port))
			lspec := listenerSpec{addr: spec.addr, port: spec.port}
			failure := r.bindFailuresLocked(spec.instance)[lspec]
			if failure.cause == "" {
				if spec.instance == "" {
					failure = listenerFailure{
						cause: "No listener accepts connections on " + endpoint +
							". Check that this address is assigned to a local interface. On the host, run ip address show to " + spec.addr.WithZone("").String() + ".",
						fix: "ze show interface",
					}
				} else {
					failure = listenerFailure{
						cause: "No listener accepts connections on " + endpoint + " in network instance " + spec.instance +
							". Check that this address is assigned to an interface in network instance " + spec.instance +
							". On the host, run ip address show vrf " + r.instanceVRFDeviceLocked(spec.instance) + " to " + spec.addr.WithZone("").String() + ".",
						fix: "ze show network instance " + spec.instance,
					}
				}
			}
			rows = append(rows, liveDiagnostic(codeDoctorBGPListenerDown, diagnostic.SeverityError, failure.cause, failure.fix))
		}
	}
	rows = append(rows, r.vrfListenerWaitFindings()...)
	if watch := r.addressWatch.Load(); watch != nil && watch.status == neighborWatchStopped {
		rows = append(rows, liveDiagnostic(codeDoctorBGPAddressWatchStopped, diagnostic.SeverityWarning,
			"Interface address changes are no longer delivered to BGP listeners: "+watch.err.Error()+". "+addressWatchRemedy(watch.err), addressWatchFix(watch.err)))
	}
	if watch := r.neighborWatchState(); watch.status == neighborWatchStopped {
		rows = append(rows, liveDiagnostic(codeDoctorBGPNeighborWatchStopped, diagnostic.SeverityWarning,
			"The kernel neighbor watch stopped: "+watch.err.Error()+". "+neighborWatchFix(watch.err), "ze show neighbor | limit family ipv6"))
	}
	if failure := r.addressTableFailure.Load(); failure != nil {
		rows = append(rows, liveDiagnostic(codeDoctorBGPAddressReadFailed, diagnostic.SeverityWarning,
			"BGP could not refresh listener addresses from the kernel: "+failure.cause.Error(), "ze show interface | summary"))
	}
	totalPeers := r.totalPeerCountLocked()
	if failure := r.linkScopeFailure.Load(); failure != nil && totalPeers != 0 {
		rows = append(rows, liveDiagnostic(codeDoctorBGPAddressReadFailed, diagnostic.SeverityWarning,
			"BGP could not refresh peer next-hop addresses from the kernel: "+failure.cause.Error(), "ze show interface | summary"))
	}
	if failure := r.neighborRefreshFailure.Load(); failure != nil && totalPeers != 0 {
		rows = append(rows, liveDiagnostic(codeDoctorBGPNeighborWatchStopped, diagnostic.SeverityWarning,
			"The last refresh of BGP peer neighbor tables failed: "+failure.cause.Error()+". "+NeighborTableFix(failure.cause), "ze show neighbor | limit family ipv6"))
	}
	rows = r.recoveryOwnerFindings(rows)
	if r.recentUpdates != nil {
		rows = append(rows, r.recentUpdates.ackTrackingFindings()...)
		if row, ok := r.recentUpdates.pressureFinding(); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

// unenforcedPathsLimit carries the original family identity. A private family
// with no NLRI splitter cannot be recovered by parsing its display name.
type unenforcedPathsLimit struct {
	family    family.Family
	limit     uint16
	direction capability.AddPathMode
}

func (nc *NegotiatedCapabilities) rememberUnenforcedLimits(limits map[family.Family]uint16, modes map[family.Family]capability.AddPathMode, direction capability.AddPathMode) {
	for fam, limit := range limits {
		if pathsLimitApplies(limit, modes[fam], direction) && !pathsLimitEnforceable(fam) {
			nc.unenforcedLimits = append(nc.unenforcedLimits, unenforcedPathsLimit{fam, limit, direction})
		}
	}
}

type captureStop struct {
	cause   string
	setting string // editor statement relative to the configured peer
}

func (input *captureInput) recordStop(cause, setting string) {
	input.failure.CompareAndSwap(nil, &captureStop{cause, setting})
}

func (input *captureInput) stoppedCapture() *captureStop {
	return input.failure.Load()
}

func (p *Peer) livePeerFindings(settings *PeerSettings, state PeerState) []diagnostic.Diagnostic {
	var rows []diagnostic.Diagnostic
	if hold := p.prefixHold.Load(); hold != nil {
		rows = append(rows, p.prefixHoldFinding(settings, hold))
	}
	if state != PeerStateEstablished {
		if row, waits := p.addressWaitFinding(settings); waits {
			rows = append(rows, row)
		}
		if row, waits := p.filterWaitFinding(settings); waits {
			rows = append(rows, row)
		}
	}
	p.mu.RLock()
	missingReceive := p.recvCtx != nil && p.recvCtxID == 0
	missingSend := p.sendCtx.Load() != nil && p.sendCtxID == 0
	session := p.session
	p.mu.RUnlock()
	if missingReceive || missingSend {
		direction := addPathReceiveDirection
		if missingSend && missingReceive {
			direction = "receive and send"
		} else if missingSend {
			direction = addPathSendDirection
		}
		rows = append(rows, liveDiagnostic(codeDoctorBGPContextExhausted, diagnostic.SeverityError,
			"BGP peer "+p.addrString+" has no "+direction+" encoding context ID. Registry occupancy: "+
				strconv.Itoa(bgpctx.Registry.Count())+". UPDATEs bypass ASN width and ADD-PATH conversion. "+
				"The generated systemd unit and gokrazy start Ze again. If Ze runs without a supervisor, start it again after the daemon exits.",
			"ze request restart"))
	}
	if cfg := settings.BFD; cfg != nil && cfg.Enabled {
		p.bfd.mu.Lock()
		failure := p.bfd.failure
		p.bfd.mu.Unlock()
		if failure != "" {
			mode, severity := "non-strict", diagnostic.SeverityWarning
			if cfg.Strict {
				mode, severity = "strict", diagnostic.SeverityError
			}
			rows = append(rows, liveDiagnostic(codeDoctorBGPBFDUnavailable, severity,
				"BGP peer "+p.addrString+" has no BFD session ("+mode+"): "+failure, fixBFDUnavailable))
		}
	}
	if session != nil {
		if !session.tearingDown.Load() {
			request := "request " + operatorInstancePrefix(settings.NetworkInstance) + "peer " + p.addrString
			if session.bindingRestartRefused.Load() {
				rows = append(rows, liveDiagnostic(codeDoctorBGPTeardownNotQueued, diagnostic.SeverityError,
					"BGP peer "+p.addrString+" could not queue a session restart to catch up newly attached processes. The newly attached processes may lack routes received before their attachment. Retry the restart when the queue drains.", request+" teardown 6"))
			}
			if p.AdminDown() && session.adminCloseRefused.Load() {
				rows = append(rows, liveDiagnostic(codeDoctorBGPTeardownNotQueued, diagnostic.SeverityError,
					"BGP peer "+p.addrString+" is administratively held, but its session could not queue the shutdown. Retry when the queue drains.", request+" disable"))
			}
		}
		if session.readBufferStarved.Load() {
			mux := bufMuxStd.mux
			mux.mu.Lock()
			var budget int64
			if mux.budget != nil {
				budget = mux.budget.maxBytes.Load()
			}
			mux.mu.Unlock()
			message := "BGP peer " + p.addrString + " is waiting for a read buffer. Shared pool budget: " + textbuf.StringInt(budget) + " bytes."
			fix := fixCachePressure
			// A new block must fit in full. With both pool sizes on one budget,
			// one extended block also covers a standard session.
			block := int64(bufMuxExt.mux.blockBytes())
			if budget > 0 && budget <= math.MaxUint32-block {
				fix = "set environment reactor forward-pool-max-bytes " + textbuf.StringInt(budget+block)
			}
			rows = append(rows, liveDiagnostic(codeDoctorBGPReadPaused, diagnostic.SeverityWarning, message, fix))
		}
		if writer := session.captureWriter; writer != nil {
			if stopped := writer.stoppedCapture(); stopped != nil {
				fix := "set " + peerListenOwner(settings) + " capture " + stopped.setting
				rows = append(rows, liveDiagnostic(codeDoctorBGPCaptureStopped, diagnostic.SeverityWarning,
					"BGP peer "+p.addrString+" stopped recording "+writer.Path()+": "+stopped.cause, fix))
			}
		}
	}
	nc := p.negotiated.Load()
	if state != PeerStateEstablished {
		return rows
	}
	if nc == nil {
		return rows
	}
	for _, cap := range settings.Capabilities {
		mp, ok := cap.(*capability.Multiprotocol)
		if !ok {
			continue
		}
		fam := family.Family{AFI: mp.AFI, SAFI: mp.SAFI}
		if !nc.Has(fam) {
			name := settings.configuredFamilyName(fam)
			rows = append(rows, liveDiagnostic(codeDoctorBGPFamilyNotNegotiated, diagnostic.SeverityWarning,
				"BGP peer "+p.addrString+" did not negotiate configured family "+name+". Enable it on the remote peer or disable it locally.",
				familyDisableFix(settings, name)))
		}
	}
	for _, limit := range nc.unenforcedLimits {
		direction := addPathReceiveDirection
		if limit.direction == capability.AddPathSend {
			direction = addPathSendDirection
		}
		name := settings.configuredFamilyName(limit.family)
		rows = append(rows, liveDiagnostic(codeDoctorBGPPathsLimitUnenforced, diagnostic.SeverityWarning,
			"BGP peer "+p.addrString+" negotiated "+direction+" PATHS-LIMIT "+strconv.Itoa(int(limit.limit))+" for "+name+
				". No loaded NLRI splitter can count these paths.", familyDisableFix(settings, name)))
	}
	return rows
}

// familyDisableFix masks the family at the peer or its dynamic group, so the
// edit also works when the family comes from an inherited configuration layer.
// The BGP config reader skips a disabled key before resolving its registration.
func familyDisableFix(settings *PeerSettings, name string) string {
	return "set " + peerListenOwner(settings) + " session family " + name + " mode disable"
}

func (p *Peer) prefixHoldFinding(settings *PeerSettings, hold *prefixLimitError) diagnostic.Diagnostic {
	if hold.Family == "" {
		return liveDiagnostic(codeDoctorBGPPrefixHold, diagnostic.SeverityError,
			"BGP peer "+p.addrString+" is held down after exceeding a prefix limit. The session did not record which family exceeded its maximum.",
			peerShowFixInInstance(settings.NetworkInstance, p.addrString))
	}
	var message textbuf.Buffer
	message.Str("BGP peer ").Str(p.addrString).Str(" is held down after ").Str(hold.Family).
		Str(" prefix count ").Int(hold.Count).Str(" exceeded the maximum ").Uint32(hold.Maximum).Byte('.')
	return liveDiagnostic(codeDoctorBGPPrefixHold, diagnostic.SeverityError, message.String(),
		prefixMaximumFix(peerListenOwner(settings), hold.Family))
}
