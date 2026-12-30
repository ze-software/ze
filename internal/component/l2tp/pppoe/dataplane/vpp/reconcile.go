// Design: docs/architecture/l2tp/bng-5-pppoe.md -- retained VPP ownership
// Related: reconcile_map.go -- control leases; reconcile_doctor.go -- reports
package vpp

import (
	"context"
	"errors"
	"fmt"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"

	pppoeapi "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Reconciliation is a value snapshot, including reservations still unresolved.
// A successful read with a nonzero pending count is not a clean release.
type Reconciliation struct {
	PendingSessions uint32
	PendingAccesses uint32
}

type retainedSession struct {
	reservation *macReservation
	mutation    *pendingMutation
}
type nativeSessionKey struct {
	mac [6]byte
	sid uint16
}

func init() {
	if err := vppcomp.RegisterProcessExitObserver("pppoe-session-dataplane", retireSessionProcess); err != nil {
		panic("BUG: VPP PPPoE retirement registration failed: " + err.Error())
	}
}

// Reconcile retries only this provider's retained cleanup, on the original
// immutable connection. A failed or changed connection cannot authorize an
// old owner to use a new one. Unknown creations are released only by completed
// absence readback or an actual supervised process exit; presence is never
// converted to deletion authority. Safe for concurrent calls and admissions.
var errRetiredProcess = errors.New("pppoe-vpp: retained VPP process exited")

var captureCurrentForReconcileFn = captureAPI

func Reconcile(ctx context.Context) (Reconciliation, error) {
	if ctx == nil {
		return Reconciliation{}, errors.New("pppoe-vpp: reconciliation requires a context")
	}
	if err := ctx.Err(); err != nil {
		return Reconciliation{}, err
	}
	retireSessionProcess(nil)
	var current *binaryAPI
	var captureErr error
	if retainedRequiresProcessLease() {
		current, captureErr = captureCurrentForReconcileFn(ctx)
		if current != nil {
			defer current.releaseLeaseRef()
		}
	}
	status, err := reconcileWithAPI(ctx, current)
	return status, errors.Join(captureErr, err)
}

func retainedRequiresProcessLease() bool {
	macReservations.Lock()
	for _, reservation := range macReservations.held {
		if reservation.pending == nil {
			continue
		}
		apiClient := reservation.pending.api
		if apiClient == nil {
			continue
		}
		if apiClient.processExited() {
			continue
		}
		if apiClient.lease != nil {
			macReservations.Unlock()
			return true
		}
		if apiClient.connector != nil {
			macReservations.Unlock()
			return true
		}
	}
	macReservations.Unlock()
	return preparedVPPMaps.retainedRequiresProcessLease()
}

func reconcileTargetAPI(oldAPI, current *binaryAPI) (*binaryAPI, error) {
	if oldAPI == nil {
		return nil, errors.New("pppoe-vpp: retained owner has no API identity")
	}
	if oldAPI.processExited() {
		return nil, errRetiredProcess
	}
	if current == nil {
		if oldAPI.lease == nil {
			if oldAPI.connector == nil {
				return oldAPI, nil
			}
		}
		return nil, errors.New("pppoe-vpp: reconciliation requires current VPP process lease")
	}
	if current.processExited() {
		return nil, errors.New("pppoe-vpp: current VPP API process has already exited")
	}
	if oldAPI.connector == nil {
		return nil, errors.New("pppoe-vpp: retained resource has no VPP connector")
	}
	if current.connector == nil {
		return nil, errors.New("pppoe-vpp: current API has no VPP connector")
	}
	if oldAPI.connector != current.connector {
		return nil, errors.New("pppoe-vpp: retained resource belongs to another VPP connector")
	}
	if oldAPI.generation == 0 {
		return nil, errors.New("pppoe-vpp: retained resource has no API generation")
	}
	if current.generation == 0 {
		return nil, errors.New("pppoe-vpp: current API has no API generation")
	}
	if oldAPI.lease == nil {
		return nil, errors.New("pppoe-vpp: retained resource has no process lease")
	}
	if current.lease == nil {
		return nil, errors.New("pppoe-vpp: current API has no process lease")
	}
	same, err := oldAPI.lease.SameProcess(current.lease)
	if err != nil {
		return nil, fmt.Errorf("VPP process identity comparison failed: %w", err)
	}
	if !same {
		return nil, errors.New("pppoe-vpp: VPP restarted as a new process; refusing cleanup against new generation")
	}
	return current, nil
}

type unknownTarget struct {
	item              retainedSession
	sameProcessProven bool
}

func hasProvenSameProcess(oldAPI, target, current *binaryAPI) bool {
	if current == nil {
		return false
	}
	if target != current {
		return false
	}
	if oldAPI == nil {
		return false
	}
	if oldAPI.lease == nil {
		return false
	}
	return current.lease != nil
}

func reconcileWithAPI(ctx context.Context, current *binaryAPI) (Reconciliation, error) {
	if ctx == nil {
		return Reconciliation{}, errors.New("pppoe-vpp: reconciliation requires a context")
	}
	if err := ctx.Err(); err != nil {
		return Reconciliation{}, err
	}
	retireSessionProcess(nil)
	var failure error
	unknown := make(map[*binaryAPI][]unknownTarget)
	for _, item := range retainedSessions() {
		if err := ctx.Err(); err != nil {
			failure = errors.Join(failure, err)
			break
		}
		pending := item.mutation
		if pending.api == nil {
			failure = errors.Join(failure, errors.New("retained session has no API owner"))
			continue
		}
		target, err := reconcileTargetAPI(pending.api, current)
		if errors.Is(err, errRetiredProcess) {
			if pending.session == nil {
				releaseRetainedSession(item)
				continue
			}
			if retryErr := pending.retrySessionWith(ctx, nil); retryErr == nil {
				releaseRetainedSession(item)
			} else {
				reportSessionReconciliation(pending, retryErr)
				failure = errors.Join(failure, retryErr)
			}
			continue
		}
		if err != nil {
			reportSessionReconciliation(pending, err)
			failure = errors.Join(failure, err)
			continue
		}
		if pending.session == nil {
			unknown[target] = append(unknown[target], unknownTarget{
				item:              item,
				sameProcessProven: hasProvenSameProcess(pending.api, target, current),
			})
			continue
		}
		err = pending.retrySessionWith(ctx, target)
		if err == nil {
			releaseRetainedSession(item)
		} else {
			reportSessionReconciliation(pending, err)
			failure = errors.Join(failure, err)
		}
	}
	// At most 65,534 reservations and at most that many captured API owners
	// exist. One complete dump per owner avoids a dump for every subscriber.
	for client, entries := range unknown {
		snapshots, err := client.readSessionSnapshots(ctx)
		for _, entry := range entries {
			pending := entry.item.mutation
			if err != nil {
				reportSessionReconciliation(pending, err)
				continue
			}
			matches := snapshots[nativeSessionKey{pending.request.PeerMAC, pending.request.SessionID}]
			if len(matches) == 0 {
				releaseRetainedSession(entry.item)
				continue
			}
			if len(matches) > 1 {
				dupErr := errors.New("session creation readback has multiple matching rows; refusing unsafe cleanup")
				reportSessionReconciliation(pending, dupErr)
				failure = errors.Join(failure, dupErr)
				continue
			}
			if !entry.sameProcessProven {
				reportSessionReconciliation(pending, errors.New("session creation is visible but its ownership remains unconfirmed"))
				continue
			}
			if cleanErr := reconcileUnknownVisible(ctx, client, current, entry.item, matches[0], entry.sameProcessProven); cleanErr != nil {
				reportSessionReconciliation(pending, cleanErr)
				failure = errors.Join(failure, cleanErr)
				continue
			}
			releaseRetainedSession(entry.item)
		}
		failure = errors.Join(failure, err)
	}
	accesses, err := preparedVPPMaps.reconcileRetainedWith(ctx, current)
	failure = errors.Join(failure, err)
	status := Reconciliation{PendingSessions: uint32(len(retainedSessions())), PendingAccesses: uint32(accesses)}
	if failure != nil {
		return status, opererr.Wrap(failure, "PPPoE VPP cleanup could not be confirmed",
			"Unresolved owners remain reserved; another subscriber cannot inherit their forwarding state.", "show warnings")
	}
	return status, nil
}

func clientIPUnset(addr ip_types.Address) bool {
	if addr.Af == ip_types.ADDRESS_IP6 {
		return addr.Un.GetIP6() == ip_types.IP6Address{}
	}
	if addr.Af == ip_types.ADDRESS_IP4 {
		return addr.Un.GetIP4() == ip_types.IP4Address{}
	}
	return false
}

func reconcileUnknownVisible(ctx context.Context, target, current *binaryAPI, item retainedSession, row *pppoeapi.PppoeSessionDetails, sameProcessProven bool) error {
	pending := item.mutation
	if !sameProcessProven {
		return errors.New("session creation is visible but its ownership remains unconfirmed")
	}
	if row == nil {
		return errors.New("session creation readback row is nil")
	}
	if !preparedVPPMaps.hasOwnedControlMapForAccess(pending.access, current) {
		return errors.New("session creation is visible without an owned access control mapping")
	}
	swIf := uint32(row.SwIfIndex)
	if swIf == 0 {
		return errors.New("session creation readback has zero SwIfIndex")
	}
	if swIf == noInterface {
		return errors.New("session creation readback has invalid SwIfIndex")
	}
	if uint32(row.EncapIfIndex) != pending.access {
		return errors.New("session creation readback belongs to another access interface")
	}
	if [6]byte(row.LocalMac) != pending.local {
		return errors.New("session creation readback has another local MAC")
	}
	if row.DecapVrfID != pending.table {
		return errors.New("session creation readback belongs to another routing table")
	}
	if !clientIPUnset(row.ClientIP) {
		return errors.New("session creation readback has a bound client IP")
	}
	// Quarantine before deleting so an orphaned session never forwards frames.
	if err := target.setAdmin(ctx, swIf, false); err != nil {
		return err
	}
	if err := target.setIP(ctx, swIf, false, false); err != nil {
		return err
	}
	if err := target.setIP(ctx, swIf, true, false); err != nil {
		return err
	}
	return target.remove(ctx, pending.request.SessionID, pending.request.PeerMAC, pending.table)
}

func (a *binaryAPI) processExited() bool {
	if a == nil {
		return false
	}
	return a.retired.Load()
}

// The observer performs bounded local bookkeeping only. Active owners remain
// admitted until the PPP lifetime stops them; their later Close sees the same
// connector's supervised exit fence and sends no native cleanup requests.
func retireSessionProcess(proof vppcomp.ProcessExit) {
	if proof != nil {
		preparedVPPMaps.retireProcess(proof)
		retireCoveredSessions(func(client *binaryAPI) bool {
			if client == nil {
				return false
			}
			if client.processExited() {
				return true
			}
			if client.connector == nil {
				return false
			}
			return proof.Covers(client.connector.Identity(), client.generation)
		})
		return
	}
	retireCoveredSessions(func(client *binaryAPI) bool {
		if client == nil {
			return false
		}
		return client.processExited()
	})
}

func retireCoveredSessions(covered func(*binaryAPI) bool) {
	// Admission and proof publication share this lock. Capture every API
	// before its first mutation, including active owners not yet pending.
	// A later retain sees the same retired API and cannot lose this proof.
	macReservations.Lock()
	for _, reservation := range macReservations.held {
		if reservation.api == nil {
			continue
		}
		if covered(reservation.api) {
			reservation.api.retired.Store(true)
			reservation.api.releaseLease()
		}
	}
	macReservations.Unlock()

	// Never hold the reservation mutex while joining an owner's state lock:
	// initial Close takes those locks in the opposite order when retaining.
	for _, item := range retainedSessions() {
		pending := item.mutation
		if !covered(pending.api) {
			continue
		}
		pending.api.retired.Store(true)
		pending.api.releaseLease()
		if owner := pending.session; owner != nil {
			owner.mu.Lock()
			if owner.closed {
				clear(owner.routes)
				clear(owner.stagedRoutes)
				clear(owner.addresses)
				clear(owner.withdrawals)
				// This endpoint already completed its one Close before the
				// failed native cleanup was retained. Preserve that local error.
				owner.closeErr = owner.socket.Close()
			}
			owner.mu.Unlock()
		}
		releaseRetainedSession(item)
	}
}

func retainedSessions() []retainedSession {
	macReservations.Lock()
	defer macReservations.Unlock()
	items := make([]retainedSession, 0, len(macReservations.held))
	for _, reservation := range macReservations.held {
		if reservation.pending != nil {
			items = append(items, retainedSession{reservation, reservation.pending})
		}
	}
	return items
}

func releaseRetainedSession(item retainedSession) {
	macReservations.Lock()
	defer macReservations.Unlock()
	if macReservations.held[item.reservation.mac] != item.reservation {
		return
	}
	if item.reservation.pending != item.mutation {
		return
	}
	item.reservation.pending = nil
	delete(macReservations.held, item.reservation.mac)
	clearSessionReconciliation(item.mutation)
	if item.mutation != nil {
		item.mutation.api.releaseLeaseRef()
	}
}

func (p *pendingMutation) retrySessionWith(ctx context.Context, client *binaryAPI) error {
	s := p.session
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		return errors.New("pppoe-vpp: active session cannot be reconciled as failed cleanup")
	}
	if !p.api.processExited() {
		present, err := p.readSessionIdentityWith(ctx, client)
		if err != nil {
			return err
		}
		if !present {
			if len(s.routes) != 0 {
				return errors.New("pppoe-vpp: session disappeared while owned forwarding paths remain")
			}
			s.closeErr = s.socket.Close()
			return s.closeErr
		}
	}
	cleanup := s.closeNativeWith(ctx, client)
	s.closeErr = errors.Join(s.socket.Close(), cleanup)
	return s.closeErr
}

func (p *pendingMutation) readSessionIdentityWith(ctx context.Context, client *binaryAPI) (bool, error) {
	if client == nil {
		return false, errors.New("pppoe-vpp: retained session readback has no API owner")
	}
	found := false
	s := p.session
	err := client.dump(ctx, &pppoeapi.PppoeSessionDump{SwIfIndex: interface_types.InterfaceIndex(s.identity.NativeIndex)}, 1, func(message api.Message) error {
		details, ok := message.(*pppoeapi.PppoeSessionDetails)
		if !ok {
			return fmt.Errorf("pppoe-vpp: retained session readback %T", message)
		}
		if details == nil {
			return errors.New("pppoe-vpp: retained session readback is nil")
		}
		if found {
			return errors.New("pppoe-vpp: retained session readback is duplicated")
		}
		found = true
		if uint32(details.SwIfIndex) != s.identity.NativeIndex {
			return errors.New("pppoe-vpp: retained index belongs to another interface")
		}
		if details.SessionID != p.request.SessionID {
			return errors.New("pppoe-vpp: retained index belongs to another session ID")
		}
		if [6]byte(details.ClientMac) != p.request.PeerMAC {
			return errors.New("pppoe-vpp: retained index belongs to another subscriber")
		}
		if uint32(details.EncapIfIndex) != p.access {
			return errors.New("pppoe-vpp: retained session belongs to another access")
		}
		if [6]byte(details.LocalMac) != p.local {
			return errors.New("pppoe-vpp: retained session has another local MAC")
		}
		if details.DecapVrfID != p.table {
			return errors.New("pppoe-vpp: retained session belongs to another routing table")
		}
		return nil
	})
	if err != nil {
		return found, err
	}
	if !found {
		return false, nil
	}
	if s.identity.InterfaceName != "" {
		if p.api != client {
			if err := verifyRetainedInterfaceName(ctx, client, s.identity.NativeIndex, s.identity.InterfaceName); err != nil {
				return false, err
			}
		} else if client.lease != nil {
			if err := verifyRetainedInterfaceName(ctx, client, s.identity.NativeIndex, s.identity.InterfaceName); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

func verifyRetainedInterfaceName(ctx context.Context, client *binaryAPI, index uint32, want string) error {
	name, err := client.interfaceName(ctx, index)
	if err != nil {
		return err
	}
	if name != want {
		return fmt.Errorf("pppoe-vpp: retained index belongs to interface %q instead of %q", name, want)
	}
	return nil
}

func (a *binaryAPI) readSessionSnapshots(ctx context.Context) (map[nativeSessionKey][]*pppoeapi.PppoeSessionDetails, error) {
	snapshots := make(map[nativeSessionKey][]*pppoeapi.PppoeSessionDetails)
	const sessionMax = 65534
	err := a.dump(ctx, &pppoeapi.PppoeSessionDump{SwIfIndex: interface_types.InterfaceIndex(noInterface)}, sessionMax, func(message api.Message) error {
		details, ok := message.(*pppoeapi.PppoeSessionDetails)
		if !ok {
			return fmt.Errorf("pppoe-vpp: session absence readback %T", message)
		}
		if details == nil {
			return errors.New("pppoe-vpp: session absence readback is nil")
		}
		key := nativeSessionKey{[6]byte(details.ClientMac), details.SessionID}
		snapshots[key] = append(snapshots[key], details)
		return nil
	})
	return snapshots, err
}
