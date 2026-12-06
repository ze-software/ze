// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- make-before-break reroute (AC-7)
// RFC: standards/rfc/short/rfc3209.md
// RFC: standards/rfc/short/rfc2205.md
// Related: engine.go -- sends the new PATH and tears the old LSP once up
// Related: fsm.go -- LSP.Replaces links the new LSP to the one it supersedes
//
// RFC 3209 Section 4.6.4 (make-before-break): to reroute an LSP without dropping
// traffic, the ingress signals a NEW LSP for the same SESSION using a fresh
// LSP_ID in the SENDER_TEMPLATE and the SHARED EXPLICIT (SE) reservation style.
// SE lets the new and old LSPs share bandwidth on common links so admission
// control does not double-count the reservation. Once the new LSP comes up
// (its RESV arrives) the old LSP is torn down.
package rsvpte

import (
	"net/netip"
	"time"
)

// reroute starts a make-before-break reroute of the ingress LSP identified by
// oldKey along newERO. It creates a replacement LSP with an unused LSP_ID and the
// SE style, sends its PATH, and records the link so handleResv tears the established
// predecessor down once the replacement is up. An older pending attempt is
// superseded immediately. Returns the new LSP key.
func (e *engine) reroute(oldKey lspKey, newERO []eroHop) (lspKey, bool) {
	old, ok := e.table.Get(oldKey)
	if !ok {
		return lspKey{}, false
	}

	// Snapshot the old LSP's parameters under its lock.
	old.mu.Lock()
	if old.Role != RoleIngress {
		old.mu.Unlock()
		return lspKey{}, false
	}
	bandwidth := old.Bandwidth
	setupPrio := old.SetupPriority
	holdPrio := old.HoldPriority
	replaced := oldKey
	if old.Replaces != nil {
		replaced = *old.Replaces
	}
	retirePending := old.State != LSPStateUp
	var tspec FlowSpec
	var protection *protectionRequest
	if old.PSB != nil {
		tspec = old.PSB.SenderTSpec
		protection = old.PSB.Protection
	}
	old.mu.Unlock()

	newKey := oldKey
	// RFC 3209 Section 4.6.4: "The ingress node picks a new LSP_ID to form a
	// new SENDER_TEMPLATE."
	// The uint16 walk is bounded by returning to the current generation.
	var newLSP *LSP
	for {
		newKey.LSPID++
		if newKey.LSPID == oldKey.LSPID {
			e.log.Warn("rsvp-te: no LSP ID available for make-before-break", "lsp", oldKey.String())
			return lspKey{}, false
		}
		var existed bool
		newLSP, existed = e.table.GetOrCreate(newKey)
		if !existed {
			break
		}
	}

	newLSP.locked(func() {
		e.armRerouteLocked(newLSP, newKey, replaced, newERO, tspec, protection, bandwidth, setupPrio, holdPrio)
	})

	err := e.sendPath(newLSP)
	// Superseding a pending attempt must still retire its established
	// predecessor when the newest RESV succeeds, without retaining the
	// abandoned attempt or changing its on-wire path under the same LSP ID.
	if retirePending {
		e.teardownLSP(oldKey)
	}
	if err != nil {
		e.log.Warn("rsvp-te: make-before-break PATH send failed", "lsp", newKey.String(), "error", err)
		return newKey, false
	}
	e.log.Info("rsvp-te: make-before-break started", "old", oldKey.String(), "new", newKey.String())
	return newKey, true
}

// armRerouteLocked writes the make-before-break replacement's path state.
// newLSP.mu MUST be held.
func (e *engine) armRerouteLocked(newLSP *LSP, newKey, replaced lspKey, newERO []eroHop, tspec FlowSpec,
	protection *protectionRequest, bandwidth float64, setupPrio, holdPrio uint8) {
	newLSP.Role = RoleIngress
	newLSP.Bandwidth = bandwidth
	newLSP.SetupPriority = setupPrio
	newLSP.HoldPriority = holdPrio
	newLSP.Replaces = &replaced
	newLSP.PSB = &pathStateBlock{
		Session:        sessionIPv4{TunnelEndpoint: newKey.TunnelEndpoint, TunnelID: newKey.TunnelID, ExtTunnelID: newKey.ExtTunnelID},
		SenderTemplate: senderTemplateIPv4{SenderAddr: newKey.SenderAddr, LSPID: newKey.LSPID},
		ERO:            newERO,
		RRO:            []rroEntry{{Type: RROSubIPv4, Address: e.cfg().RouterID}},
		RecordRoute:    true,
		SenderTSpec:    tspec,
		LabelRequest:   labelRequest{L3PID: 0x0800},
		RefreshPeriod:  e.cfg().RefreshPeriod,
		LastRefresh:    time.Now(),
		Protection:     protection,
	}
	newLSP.setState(LSPStatePathSent)
}

// teardownLSP tears down an ingress LSP this node head-ends: it sends a PathTear
// toward the egress so transit and egress nodes clear their state hop-by-hop (RFC
// 2205 Section 3.1.5), and releases the LSP's push entry, admission bandwidth and
// label. It is the head-end mirror of handlePathTear's relay-and-clean, used both
// to retire the old LSP after a make-before-break reroute (RFC 3209 Section 6.1)
// and to remove a tunnel deleted from configuration.
func (e *engine) teardownLSP(key lspKey) {
	lsp := e.table.Remove(key)
	if lsp == nil {
		return
	}
	// Snapshot the removed LSP's fields under its lock; a refresh or show
	// goroutine may still hold a reference until it next consults the table.
	var (
		route    PathRoute
		raw      []byte
		inLabel  uint32
		admIface string
		isBypass bool
	)
	lsp.locked(func() {
		route, raw = e.pathTearLocked(lsp)
		inLabel = lsp.InLabel
		admIface = lsp.AdmissionIface
		isBypass = lsp.IsBypass
	})

	if isBypass {
		e.clearBypassReferences(key)
	}
	if len(raw) > 0 {
		if err := e.transport.SendPath(route, raw); err != nil {
			e.log.Warn("rsvp-te: head-end PathTear send failed", "lsp", key.String(), "error", err)
		}
	}
	if admIface != "" {
		e.admission.release(admIface, key)
	}
	// A make-before-break replacement generation shares both TunnelEndpoint and
	// TunnelID (keying the same Loc-RIB Instance). Retiring the old generation
	// skips Remove so the replacement's path stays intact, while tearing down an
	// unreplaced tunnel removes only its own TunnelID instance.
	replaced := false
	for _, other := range e.table.All() {
		other.mu.Lock()
		replaced = other.Role == RoleIngress && other.State == LSPStateUp &&
			!isBypass && !other.IsBypass &&
			other.Key.TunnelEndpoint == key.TunnelEndpoint &&
			other.Key.TunnelID == key.TunnelID
		other.mu.Unlock()
		if replaced {
			break
		}
	}
	if e.fib != nil && !replaced {
		fec := netip.PrefixFrom(key.TunnelEndpoint, key.TunnelEndpoint.BitLen())
		tableID := uint32(0)
		if isBypass {
			tableID = bypassTableID(key)
		}
		if err := e.fib.removePush(fec, tableID, uint32(key.TunnelID)); err != nil {
			e.log.Warn("rsvp-te: head-end fib remove failed", "lsp", key.String(), "error", err)
		}
	}
	e.table.releaseLabel(inLabel)
	emitLSPDown(e.log, lsp, e.table.Len())
	e.log.Info("rsvp-te: ingress LSP torn down", "lsp", key.String())
}

// pathTearLocked snapshots the sender identity and exact forwarding context
// before either the protected reservation or its bypass is withdrawn.
func (e *engine) pathTearLocked(lsp *LSP) (PathRoute, []byte) {
	if lsp.PSB == nil || lsp.Role == RoleEgress {
		return PathRoute{}, nil
	}
	psb := lsp.PSB
	route := e.pathRoute(psb, lsp.NextHop)
	if lsp.ProtectionInUse && lsp.Bypass != nil {
		backup := *psb
		backup.SenderTemplate.SenderAddr = lsp.RepairSender
		psb = &backup
		route.Source = lsp.RepairSender
		route.NextHop = lsp.Bypass.TunnelEndpoint
		route.Lookup = lsp.Bypass.TunnelEndpoint
		route.IfIndex = 0
		route.TableID = bypassTableID(*lsp.Bypass)
	}
	return route, buildPathTear(psb, e.cfg().RouterID)
}

// shutdown runs after signaling, refresh and cleanup workers have stopped.
// Retire protected senders before removing the bypass contexts they still use.
func (e *engine) shutdown() {
	if !e.stopped.CompareAndSwap(false, true) {
		return
	}
	lsps := e.table.All()
	for pass := range 2 {
		for _, lsp := range lsps {
			var (
				role     lspRole
				isBypass bool
				route    PathRoute
				raw      []byte
			)
			lsp.locked(func() {
				role, isBypass = lsp.Role, lsp.IsBypass
				if isBypass != (pass == 1) {
					return
				}
				if role != RoleIngress {
					route, raw = e.pathTearLocked(lsp)
				}
			})
			if isBypass != (pass == 1) {
				continue
			}
			if role == RoleIngress {
				e.teardownLSP(lsp.Key)
				continue
			}
			if len(raw) > 0 {
				if err := e.transport.SendPath(route, raw); err != nil {
					e.log.Warn("rsvp-te: shutdown PathTear failed", "lsp", lsp.Key.String(), "error", err)
				}
			}
			e.tearLSPLocal(lsp.Key)
		}
	}
	if err := e.transport.Close(); err != nil {
		e.log.Warn("rsvp-te: transport close", "error", err)
	}
}
