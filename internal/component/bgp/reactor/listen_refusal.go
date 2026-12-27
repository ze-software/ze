// Design: docs/architecture/behavior/peer-lifecycle.md — when a passive peer gets its listener, and what a refused one says
// Overview: reactor.go — startListenerForAddressPort, the one place a BGP listening socket is born
// Related: ../../../core/network/listen_error.go — ListenError, the operator error every listen route reports

package reactor

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"syscall"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// listenOwnerUnknown is the owner a refusal names when no peer or group of the
// running configuration claims the endpoint any more: the refusal still names
// the subsystem, never a blank.
const listenOwnerUnknown = "bgp"

// listenRefusalInInstance is the operator error for a BGP listener on addr:port
// in instance the kernel refused. For a named network instance, the owner names
// the instance ("network instance <name> bgp ...") and the fix inspects it.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) listenRefusalInInstance(instance string, addr netip.Addr, port int, cause error) *opererr.Error {
	return network.ListenError(network.ListenSite{
		Network:  "tcp",
		Endpoint: netip.AddrPortFrom(addr, uint16(port)), //nolint:gosec // peerListenPort answers a configured TCP port, which fits a uint16
		Owner:    r.listenOwnerInInstance(instance, addr, port),
	}, cause)
}

// listenerDoctorFailure keeps the bind cause and host guidance in the Doctor
// message. The separate fix is the Ze command that inspects the failed bind.
func listenerDoctorFailure(refusal *opererr.Error) listenerFailure {
	message := refusal.Problem() + ". " + refusal.Why()
	if cause := refusal.Unwrap(); cause != nil {
		message += " (" + cause.Error() + ")"
	}
	message += "."
	if advice := refusal.Fix(); advice != "ze doctor" {
		message += " Host guidance is " + advice + "."
	}
	fix := reactorLogInspection
	if errors.Is(refusal, syscall.EADDRNOTAVAIL) {
		fix = "ze show interface"
	}
	return listenerFailure{cause: message, fix: fix}
}

// listenOwner names what in the default instance asks for a listener on
// addr:port. Caller MUST hold r.mu (read or write).
func (r *Reactor) listenOwner(addr netip.Addr, port int) string {
	return r.listenOwnerInInstance("", addr, port)
}

// listenOwnerInInstance names what in instance asks for a listener on addr:port,
// as the operator wrote it: "bgp peer upstream1" in the default instance or
// "network instance red bgp peer upstream1" in a named VRF.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) listenOwnerInInstance(instance string, addr netip.Addr, port int) string {
	inst := canonicalInstance(instance)
	prefix := operatorInstancePrefix(inst)
	var owners []string
	for _, peer := range r.peerMapLocked(inst) {
		settings := peer.Settings()
		if r.claimsListener(settings, addr, port) {
			owners = append(owners, peerListenOwner(settings))
		}
	}
	for _, dg := range r.dynamicGroupsLocked(inst) {
		if r.claimsListener(dg.Settings, addr, port) {
			owners = append(owners, prefix+"bgp group "+dg.GroupName)
		}
	}
	if len(owners) == 0 {
		return prefix + listenOwnerUnknown
	}
	slices.Sort(owners)
	owners = slices.Compact(owners)
	if len(owners) == 1 {
		return owners[0]
	}
	return owners[0] + " and " + strconv.Itoa(len(owners)-1) + " more"
}

// claimsListener reports whether settings asks for a listener on addr:port.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) claimsListener(settings *PeerSettings, addr netip.Addr, port int) bool {
	if settings == nil {
		return false
	}
	if !settings.LocalAddress.IsValid() {
		return false
	}
	if !settings.Connection.IsPassive() {
		return false
	}
	if r.peerListenPort(settings) != port {
		return false
	}
	return sameTransportAddress(settings.LocalAddress, addr)
}

// peerListenOwner names a peer as the operator configured it: a dynamic peer
// by the group whose template made it, a configured peer by its name, or by its
// address when it has none. Named-instance peers carry "network instance <name> ".
func peerListenOwner(settings *PeerSettings) string {
	prefix := operatorInstancePrefix(settings.NetworkInstance)
	if settings.IsDynamic {
		return prefix + "bgp group " + settings.GroupName
	}
	if settings.GroupName != "" && settings.Name != "" {
		return prefix + "bgp group " + settings.GroupName + " peer " + settings.Name
	}
	if settings.Name != "" {
		return prefix + "bgp peer " + settings.Name
	}
	return prefix + "bgp peer " + settings.Address.String()
}

// logListenRefusal logs a failed BGP bind that leaves an existing listener
// claim without a socket. A dynamic group or newly usable address has no
// caller to inform. A refused MD5 peer addition also uses this log so the
// other peers sharing its listener have a record of the bind failure.
//
// It takes no lock, so a caller may hold r.mu.
func logListenRefusal(err error) {
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		// Every refusal startListenerForAddressPort answers is an operator error
		// but the stop's seal, which its callers handle before this. A plain
		// error here is that contract broken, logged as it is rather than lost.
		reactorLogger().Error("bgp listener did not start", "error", err,
			"code", codeDoctorBGPListenerDown, "fix", "ze doctor")
		return
	}
	reactorLogger().LogAttrs(context.Background(), slog.LevelError, refusal.Problem(),
		refusal.LogAttrs(slog.String("code", codeDoctorBGPListenerDown))...)
}
