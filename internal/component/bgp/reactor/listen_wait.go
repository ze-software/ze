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

// addressOwedInInstance is the instance-scoped question whether interfaces in
// instance still owe an address. For the default instance ("") it delegates to
// addressOwed so existing default-instance tests keep working.
var addressOwedInInstance = func(instance string, addr netip.Addr) bool {
	if canonicalInstance(instance) == "" {
		return addressOwed(addr)
	}
	return network.AddressOwedInInstance(instance, addr)
}

// addressInDetection is the question whether an address is in duplicate address
// detection. It is network.AddressInDetection; a test replaces it and restores
// it in t.Cleanup.
var addressInDetection = network.AddressInDetection

// addressInDetectionInInstance is the instance-scoped question whether an
// address in instance is in duplicate address detection. For the default
// instance ("") it delegates to addressInDetection.
var addressInDetectionInInstance = func(instance string, addr netip.Addr) (bool, error) {
	if canonicalInstance(instance) == "" {
		return addressInDetection(addr)
	}
	return network.AddressInDetectionInInstance(instance, addr)
}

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

// listenerWaitForInInstance answers what a listener on addr in instance waits
// for, once the kernel said that no device holds addr (EADDRNOTAVAIL). No other
// refusal may wait. An address that is neither owed nor in detection in
// instance is a mistake of the configuration, so its refusal stands.
func listenerWaitForInInstance(instance string, addr netip.Addr) listenerWait {
	inst := canonicalInstance(instance)
	if addressOwedInInstance(inst, addr) {
		return listenerWaitOwed
	}
	detecting, err := addressInDetectionInInstance(inst, addr)
	// refuse-by-default: guards startListenerForAddressPortInInstance -- an address table that cannot be read shows no detection, so the refusal stands
	if err != nil {
		reactorLogger().Warn("cannot tell whether a BGP listen address is in duplicate address detection, so its listener does not wait",
			"code", codeDoctorBGPAddressReadFailed, "network-instance", metricInstanceLabel(inst), "address", addr, "error", err, "fix", "ze show interface | summary")
		return listenerWaitNone
	}
	if detecting {
		return listenerWaitDetection
	}
	return listenerWaitNone
}

// awaitAddressInInstanceLocked records the listener on addr:port in instance,
// whose bind answered refusal, as one that waits, and hands the address to
// addressWatchWorker. Caller MUST hold r.mu for writing.
func (r *Reactor) awaitAddressInInstanceLocked(instance string, addr netip.Addr, port int, refusal *opererr.Error, wait listenerWait) {
	inst := canonicalInstance(instance)
	failure := listenerDoctorFailure(refusal)
	failure.cause += " " + wait.message()
	failure.fix = "ze show interface"
	failure.waits = true
	waited := r.listenerWaitsInInstanceLocked(inst, addr, port)
	r.recordBindFailureInInstanceLocked(inst, addr, port, failure)
	if waited {
		return
	}
	reactorLogger().Warn("bgp listener waits for its address",
		"code", codeDoctorBGPListenerDown, "network-instance", metricInstanceLabel(inst),
		"address", addr, "port", port,
		"why", wait.message(), "error", refusal.Unwrap(), "fix", failure.fix)
	select {
	case r.addressAwaited <- struct{}{}:
	default:
		// A wake is pending already, and the read it causes sees this wait.
	}
}

func (r *Reactor) waitGoesOnInInstanceLocked(instance string, addr netip.Addr, port int, refused error) bool {
	if !errors.Is(refused, syscall.EADDRNOTAVAIL) {
		return false
	}
	return r.listenerWaitsInInstanceLocked(instance, addr, port)
}

func (r *Reactor) listenerWaitsInInstanceLocked(instance string, addr netip.Addr, port int) bool {
	for spec, failure := range r.bindFailuresLocked(instance) {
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

func (r *Reactor) recordBindFailureInInstanceLocked(instance string, addr netip.Addr, port int, failure listenerFailure) {
	inst := canonicalInstance(instance)
	failures := r.bindFailuresLocked(inst)
	if failures == nil {
		failures = make(map[listenerSpec]listenerFailure)
		r.setBindFailuresLocked(inst, failures)
	}
	for _, spec := range r.listenerSpecsInInstance(inst) {
		if spec.port != port {
			continue
		}
		if sameTransportAddress(spec.addr, addr) {
			failures[spec] = failure
		}
	}
}

// awaitedAddresses answers the address of each default-instance listener that
// waits, as the configuration spells it. MUST be called without r.mu held.
func (r *Reactor) awaitedAddresses() map[netip.Addr]struct{} {
	byInst := r.awaitedAddressesByInstance()
	if m := byInst[""]; m != nil {
		return m
	}
	return make(map[netip.Addr]struct{})
}

// awaitedAddressesByInstance answers, per canonical instance, the address of
// each listener that waits for its address. MUST be called without r.mu held.
func (r *Reactor) awaitedAddressesByInstance() map[string]map[netip.Addr]struct{} {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]map[netip.Addr]struct{})
	for _, inst := range r.activeInstancesLocked() {
		for spec, failure := range r.bindFailuresLocked(inst) {
			if !failure.waits {
				continue
			}
			m := out[inst]
			if m == nil {
				m = make(map[netip.Addr]struct{})
				out[inst] = m
			}
			m[spec.addr] = struct{}{}
		}
	}
	return out
}
