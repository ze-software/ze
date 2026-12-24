// Design: docs/architecture/bgp/interface-event-reactions.md -- a listener waits for an address that is on its way
//
// A refused bind stops the start and refuses a reload. One refusal does not:
// the address that no device holds yet, and that will come without the operator.
// The listener then waits, its refusal stays on record for doctor, and the
// address watch opens it.

package reactor

import (
	"errors"
	"net/netip"
	"syscall"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// addressOwed is the question whether the interfaces still owe an address. It
// is network.AddressOwed; a test replaces it and restores it in t.Cleanup,
// because the registry behind it is a one-shot slot.
var addressOwed = network.AddressOwed

// addressInDetection is the question whether an address is in duplicate address
// detection. It is network.AddressInDetection; a test replaces it and restores
// it in t.Cleanup.
var addressInDetection = network.AddressInDetection

// listenerWait is what a listener waits for. The zero value is nothing: the
// refusal of its bind stands.
type listenerWait uint8

const (
	listenerWaitNone listenerWait = iota
	// listenerWaitOwed: the interface configuration gives the address to an
	// interface, and its apply has not ended well yet.
	listenerWaitOwed
	// listenerWaitDetection: an interface holds the address, and duplicate
	// address detection still runs on it.
	listenerWaitDetection
)

// message tells the operator what the listener waits for, what ends the wait
// and what it means when nothing does.
func (w listenerWait) message() string {
	switch w {
	case listenerWaitOwed:
		return "The interface configuration has this address and it is not in place yet, so BGP waits: the listener opens by itself when the address appears. " +
			"If it does not appear, the other findings about its interface say why."
	case listenerWaitDetection:
		return "IPv6 duplicate address detection still ran on this address, so BGP waits: the listener opens by itself when the detection ends well. " +
			"If the listener stays closed, another host has the address."
	case listenerWaitNone:
		return ""
	}
	return ""
}

// listenerWaitFor answers what a listener on addr waits for, once the kernel
// said that no device holds addr (EADDRNOTAVAIL). No other refusal may wait. An
// address that is neither owed nor in detection is a mistake of the
// configuration, so its refusal stands.
func listenerWaitFor(addr netip.Addr) listenerWait {
	if addressOwed(addr) {
		return listenerWaitOwed
	}
	detecting, err := addressInDetection(addr)
	// refuse-by-default: guards startListenerForAddressPort -- an address table that cannot be read shows no detection, so the refusal stands
	if err != nil {
		reactorLogger().Warn("cannot tell whether a BGP listen address is in duplicate address detection, so its listener does not wait",
			"code", codeDoctorBGPAddressReadFailed, "address", addr, "error", err, "fix", "ze show interface | summary")
		return listenerWaitNone
	}
	if detecting {
		return listenerWaitDetection
	}
	return listenerWaitNone
}

// awaitAddressLocked records the listener on addr:port, whose bind answered
// refusal, as one that waits, and hands the address to addressWatchWorker. The
// worker owns what the watch has acted on (addressSync.applied), so nothing
// here edits it.
//
// Only a wait that is new wakes the worker. The worker itself tries a waiting
// listener again on each read, and a wake from there would have no end.
// Caller MUST hold r.mu for writing.
func (r *Reactor) awaitAddressLocked(addr netip.Addr, port int, refusal *opererr.Error, wait listenerWait) {
	failure := listenerDoctorFailure(refusal)
	failure.cause += " " + wait.message()
	failure.waits = true
	waited := r.listenerWaitsLocked(addr, port)
	r.recordBindFailureLocked(addr, port, failure)
	if waited {
		return
	}
	reactorLogger().Warn("bgp listener waits for its address",
		"code", codeDoctorBGPListenerDown, "address", addr, "port", port,
		"why", wait.message(), "error", refusal.Unwrap(), "fix", failure.fix)
	select {
	case r.addressAwaited <- struct{}{}:
	default:
		// A wake is pending already, and the read it causes sees this wait.
	}
}

// waitGoesOnLocked reports whether the listener on addr:port waits already and
// refused, the answer to its bind, still says that no device holds the address.
// The record then stays as it is: the claimant that waits was accepted, and the
// record says what a wait that does not end means.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) waitGoesOnLocked(addr netip.Addr, port int, refused error) bool {
	if !errors.Is(refused, syscall.EADDRNOTAVAIL) {
		return false
	}
	return r.listenerWaitsLocked(addr, port)
}

// listenerWaitsLocked reports whether the listener on addr:port is recorded as
// one that waits for its address. Caller MUST hold r.mu (read or write).
func (r *Reactor) listenerWaitsLocked(addr netip.Addr, port int) bool {
	for spec, failure := range r.bindFailures {
		if !failure.waits {
			continue
		}
		if spec.port != port {
			continue
		}
		if sameTransportAddress(spec.addr, addr) {
			return true
		}
	}
	return false
}

// recordBindFailureLocked keeps failure for each configured endpoint that
// addr:port serves. Caller MUST hold r.mu for writing.
func (r *Reactor) recordBindFailureLocked(addr netip.Addr, port int, failure listenerFailure) {
	if r.bindFailures == nil {
		r.bindFailures = make(map[listenerSpec]listenerFailure)
	}
	for _, spec := range r.listenerSpecs() {
		if spec.port != port {
			continue
		}
		if sameTransportAddress(spec.addr, addr) {
			r.bindFailures[spec] = failure
		}
	}
}

// awaitedAddresses answers the address of each listener that waits, as the
// configuration spells it. MUST be called without r.mu held.
func (r *Reactor) awaitedAddresses() map[netip.Addr]struct{} {
	r.mu.RLock()
	defer r.mu.RUnlock()
	awaited := make(map[netip.Addr]struct{})
	for spec, failure := range r.bindFailures {
		if failure.waits {
			awaited[spec.addr] = struct{}{}
		}
	}
	return awaited
}
