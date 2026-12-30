// Design: docs/architecture/core-design.md -- GR restart marker for Restarting Speaker detection
// RFC: standards/rfc/short/rfc4724.md
//
// Package grmarker reads the RFC 4724 restart window from the declared
// capabilities, and sets the two restart bits of the ones carried in OPEN.
package grmarker

import "github.com/ze-software/ze/internal/component/plugin"

// grCapCode is the BGP capability code for Graceful Restart (RFC 4724).
const grCapCode = 64

// rBitMask is the Restart State bit mask for byte 0 of the GR capability value.
// RFC 4724 Section 3: bit 7 of byte 0 (MSB of Restart Flags nibble).
const rBitMask = 0x80

// fBitMask is the Forwarding State bit mask of a per-family Flags octet.
// RFC 4724 Section 3: "The most significant bit is defined as the Forwarding
// State (F) bit".
const fBitMask = 0x80

// grPrefixLen is the length of the Restart Flags and Restart Time pair that
// opens a code-64 capability value, before the first address-family tuple.
const grPrefixLen = 2

// grTupleLen is the wire length of one <AFI, SAFI, Flags for address family>
// tuple: 2 octets of AFI, 1 of SAFI, 1 of flags.
const grTupleLen = 4

// grTupleFlagsOffset is the position of the Flags octet inside one tuple.
const grTupleFlagsOffset = 3

// SetFBit returns a copy of the capabilities with the Forwarding State bit
// (F=1) set on every <AFI, SAFI, Flags> tuple of every code-64 capability.
// Non-code-64 capabilities, and values too short to carry a tuple, are
// returned unchanged. The original Value slices are never modified.
//
// RFC 4724 Section 3: "The most significant bit is defined as the Forwarding
// State (F) bit, which can be used to indicate whether the forwarding state
// for routes that were advertised with the given AFI and SAFI has indeed been
// preserved during the previous BGP restart."
//
// The caller decides WHETHER the state was preserved, and it applies this to
// every tuple rather than to a chosen subset. Ze installs the routes of every
// family it carries through one forwarding plane, so that plane keeping its
// routes across the restart is one answer for all of them, and a per-family
// answer would be a distinction Ze cannot produce
// (Peer.getPluginCapabilities, internal/component/bgp/reactor/peer.go).
//
// RFC 4724 Section 4.1: "the 'Forwarding State' bit for an address family in
// the capability can be set only if the forwarding state has indeed been
// preserved for that address family during the restart." So this runs only
// inside the window of a planned restart, and never on a cold start or after a
// crash. SetRBit has a condition of its own.
func SetFBit(caps []plugin.InjectedCapability) []plugin.InjectedCapability {
	result := make([]plugin.InjectedCapability, len(caps))
	for i, ic := range caps {
		result[i] = ic
		if ic.Code != grCapCode || len(ic.Value) < grPrefixLen+grTupleLen {
			continue
		}
		// Copy the Value slice so the original is not modified.
		valueCopy := make([]byte, len(ic.Value))
		copy(valueCopy, ic.Value)
		for off := grPrefixLen; off+grTupleLen <= len(valueCopy); off += grTupleLen {
			valueCopy[off+grTupleFlagsOffset] |= fBitMask
		}
		result[i].Value = valueCopy
	}
	return result
}

// RestartWindow returns the longest advertised restart time in seconds and
// the declaration that supplies it. A zero-second value still declares GR.
func RestartWindow(caps []plugin.InjectedCapability) (int, *plugin.InjectedCapability) {
	var seconds int
	var owner *plugin.InjectedCapability
	for idx := range caps {
		capability := &caps[idx]
		if capability.Code != grCapCode {
			continue
		}
		if len(capability.Value) < grPrefixLen {
			continue
		}
		// RFC 4724 Section 3 encodes Restart Time in the low twelve bits.
		window := int(capability.Value[0]&0x0f)<<8 | int(capability.Value[1])
		if owner == nil || window > seconds {
			seconds = window
			owner = capability
		}
	}
	return seconds, owner
}

// SetRBit returns a copy of the capabilities with the Restart State bit (R=1)
// set on all code-64 capabilities that have at least 2 bytes of Value.
// Non-code-64 capabilities and short values are returned unchanged.
// The original Value slices are never modified.
// RFC 4724 Section 3: R-bit is bit 7 of byte 0 (0x80 mask).
func SetRBit(caps []plugin.InjectedCapability) []plugin.InjectedCapability {
	result := make([]plugin.InjectedCapability, len(caps))
	for i, ic := range caps {
		if ic.Code == grCapCode && len(ic.Value) >= 2 {
			// Copy the Value slice so the original is not modified.
			valueCopy := make([]byte, len(ic.Value))
			copy(valueCopy, ic.Value)
			valueCopy[0] |= rBitMask
			result[i] = plugin.InjectedCapability{
				Code:     ic.Code,
				Value:    valueCopy,
				Plugin:   ic.Plugin,
				PeerAddr: ic.PeerAddr,
			}
		} else {
			result[i] = ic
		}
	}
	return result
}
