// Design: docs/architecture/storage-backends.md -- the restart window of the BGP graceful-restart permission
// RFC: standards/rfc/short/rfc4724.md
// RFC: standards/rfc/short/rfc9494.md
//
// Package grmarker reads the restart window from the declared RFC 4724 and RFC
// 9494 capabilities, and sets the restart bits of the ones carried in OPEN.
package grmarker

import (
	"encoding/binary"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
)

// grCapCode is the BGP capability code for Graceful Restart (RFC 4724).
const grCapCode = 64

// llgrCapCode is the BGP capability code for Long-Lived Graceful Restart
// (RFC 9494).
const llgrCapCode = 71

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

// llgrTupleLen is the wire length of one code-71 tuple: that of code 64, then 3
// octets of Long-Lived Stale Time (RFC 9494 Section 3). No prefix stands before
// the first one.
const llgrTupleLen = 7

// tupleFlagsOffset is the position of the Flags octet inside one tuple of either
// capability.
const tupleFlagsOffset = 3

// tuples answers the address-family tuples of a code-64 or code-71 value, each
// as a part of it. It answers none for another code, and leaves out a tuple that
// is cut short.
func tuples(ic *plugin.InjectedCapability) [][]byte {
	value, length := ic.Value, llgrTupleLen
	if ic.Code == grCapCode {
		if len(value) < grPrefixLen {
			return nil
		}
		value, length = value[grPrefixLen:], grTupleLen
	} else if ic.Code != llgrCapCode {
		return nil
	}
	found := make([][]byte, 0, len(value)/length)
	for ; len(value) >= length; value = value[length:] {
		found = append(found, value[:length])
	}
	return found
}

func tupleFamily(tuple []byte) family.Family {
	return family.Family{AFI: family.AFI(binary.BigEndian.Uint16(tuple)), SAFI: family.SAFI(tuple[2])}
}

// SetFBit returns a copy of the capabilities with the Forwarding State bit
// (F=1) set on the <AFI, SAFI, Flags> tuple of every family kept says yes to, in
// code 64 and in code 71. Every other octet is returned unchanged. The original
// Value slices are never modified.
//
// RFC 4724 Section 3: "The most significant bit is defined as the Forwarding
// State (F) bit, which can be used to indicate whether the forwarding state
// for routes that were advertised with the given AFI and SAFI has indeed been
// preserved during the previous BGP restart." RFC 9494 Section 3.1 gives the bit
// of code 71 the same meaning, and Section 5 wants both to agree: "If the LLGR F
// bit is set, the corresponding GR F bit should also be set".
//
// kept answers for one family, because a forwarding plane keeps some families and
// not others: the kernel keeps unicast routes, and no FlowSpec rule. It is asked
// only about a tuple whose bit is still clear, so a bit that the configuration
// set stays, and kept hears of no family that needs no answer. It MUST give one
// answer for one family during the call.
func SetFBit(caps []plugin.InjectedCapability, kept func(fam family.Family) bool) []plugin.InjectedCapability {
	result := slices.Clone(caps)
	for i := range result {
		// Copy the Value slice so the original is not modified.
		result[i].Value = slices.Clone(result[i].Value)
		for _, tuple := range tuples(&result[i]) {
			if tuple[tupleFlagsOffset]&fBitMask != 0 {
				continue
			}
			if kept(tupleFamily(tuple)) {
				tuple[tupleFlagsOffset] |= fBitMask
			}
		}
	}
	return result
}

// peerFamily is one family of what is declared to one peer.
type peerFamily struct {
	instance string
	peer     string // PeerAddr of the declaration
	family   family.Family
}

// RestartWindow returns how long in seconds a neighbor can keep the routes of ze
// after a restart, and the graceful-restart declaration with the longest Restart
// Time. A zero-second value still declares GR. Without a code-64 declaration
// there is no window, whatever code 71 says (RFC 9494 Section 4.5).
//
// The window is the largest sum of the Restart Time and the Long-Lived Stale Time
// for one family of one peer. A family that only code 71 lists counts with a
// Restart Time of zero.
//
// RFC 9494 Section 4.2: "The interval for which they are retained is limited by the sum of the Restart Time in the received Graceful Restart Capability and the Long-Lived Stale Time in the received Long-Lived Graceful Restart Capability."
func RestartWindow(caps []plugin.InjectedCapability) (int, *plugin.InjectedCapability) {
	var longest int
	var owner *plugin.InjectedCapability
	restartTimes := make(map[peerFamily]int)
	for idx := range caps {
		capability := &caps[idx]
		if capability.Code != grCapCode {
			continue
		}
		if len(capability.Value) < grPrefixLen {
			continue
		}
		// RFC 4724 Section 3 encodes Restart Time in the low twelve bits.
		restartTime := int(capability.Value[0]&0x0f)<<8 | int(capability.Value[1])
		if owner == nil || restartTime > longest {
			longest = restartTime
			owner = capability
		}
		for _, tuple := range tuples(capability) {
			key := peerFamily{instance: capability.NetworkInstance, peer: capability.PeerAddr, family: tupleFamily(tuple)}
			restartTimes[key] = max(restartTimes[key], restartTime)
		}
	}
	if owner == nil {
		return 0, nil
	}
	for idx := range caps {
		capability := &caps[idx]
		if capability.Code != llgrCapCode {
			continue
		}
		for _, tuple := range tuples(capability) {
			key := peerFamily{instance: capability.NetworkInstance, peer: capability.PeerAddr, family: tupleFamily(tuple)}
			// RFC 9494 Section 3.1: the Long-Lived Stale Time is the last 3 octets.
			staleTime := int(tuple[4])<<16 | int(tuple[5])<<8 | int(tuple[6])
			longest = max(longest, restartTimes[key]+staleTime)
		}
	}
	return longest, owner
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
