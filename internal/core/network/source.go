// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address
// Related: network.go -- RealDialer.SetSourceAddress consumes SourceAddress
// Related: source_vrf.go -- ListenUDPInDevice, DialUDPInDevice, DialUDPContextInDevice
// Related: internal/core/network/source/source.go -- vrfnet-free implementation shared with slogutil and crashlog

package network

import "github.com/ze-software/ze/internal/core/network/source"

// SourceKind identifies how an outbound connection selects its local source address.
type SourceKind = source.SourceKind

const (
	// SourceUnstated is the zero value: no source-address was stated, so no socket may open.
	SourceUnstated = source.SourceUnstated
	// SourceAuto asks the operating system to choose the local source address.
	SourceAuto = source.SourceAuto
	// SourceListener asks the owning service to bind one of its own non-wildcard listener addresses.
	SourceListener = source.SourceListener
	// SourceAddr pins outbound packets to a concrete local IP address.
	SourceAddr = source.SourceAddr
)

var (
	// ErrUnstatedSource is returned when a caller tries to open a socket with an unstated SourceAddress.
	ErrUnstatedSource = source.ErrUnstatedSource
	// ErrUnspecifiedSource is returned when a source-address is an unspecified address (0.0.0.0, ::, ::0, ::ffff:0:0).
	ErrUnspecifiedSource = source.ErrUnspecifiedSource
	// ErrListenerSourceUnresolved is returned when SourceListener reaches a socket before resolution.
	ErrListenerSourceUnresolved = source.ErrListenerSourceUnresolved
	// ErrSourceFamilyMismatch is returned when a concrete source address and target address have different IP families.
	ErrSourceFamilyMismatch = source.ErrSourceFamilyMismatch
)

// SourceAddress holds a parsed outbound source-address setting.
// Its zero value is SourceUnstated, which refuses to open any socket.
type SourceAddress = source.SourceAddress

// SourceAddressAuto returns a SourceAddress letting the operating system choose.
var SourceAddressAuto = source.SourceAddressAuto

// SourceAddressListener returns a SourceAddress asking the owning service to
// resolve one of its non-wildcard listener binding addresses.
var SourceAddressListener = source.SourceAddressListener

// SourceAddressFromAddr constructs a concrete SourceAddress from addr.
var SourceAddressFromAddr = source.SourceAddressFromAddr

// ParseSourceAddress parses a configured source-address value.
var ParseSourceAddress = source.ParseSourceAddress

// CheckSourceFamily checks that a concrete SourceAddress and target share the same IP family.
var CheckSourceFamily = source.CheckSourceFamily

// ListenUDP opens an unconnected UDP socket bound according to src.
var ListenUDP = source.ListenUDP

// DialUDP opens a connected UDP socket to raddr bound according to src.
var DialUDP = source.DialUDP

// DialUDPContext resolves address through LookupHost and dials the first matching UDP address.
var DialUDPContext = source.DialUDPContext

// FilterAddrsForSource filters resolved addresses against a network and concrete source family.
var FilterAddrsForSource = source.FilterAddrsForSource
