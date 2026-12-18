// Design: docs/architecture/bgp/interface-event-reactions.md -- how a session learns whether its peer is behind a gateway
// Overview: connected.go -- the connected subnets, the other half of the answer
// Related: addresses.go -- the address watcher the same package registers
//
// A connected subnet that holds a peer shows the peer to be one IP hop away. The
// reverse does not hold: the peer of a point-to-point link with /32 addresses,
// and a peer behind an on-link route (an unnumbered link), are one hop away and
// in no subnet. The route to the peer tells the two apart. The kernel interface
// backend registers the lookup at init(), whichever interface backend is active.
// With none linked, ReadAttachment answers ErrAttachmentNotRegistered, never an
// attachment (ai/rules/principles.md).

package network

import (
	"errors"
	"net/netip"
	"sync"
)

// Attachment says what the route to a remote address shows about the link
// between it and this host. The zero value is unspecified, never an answer.
type Attachment uint8

const (
	AttachmentUnspecified Attachment = iota
	// AttachmentOnLink: the route names no gateway other than the remote itself,
	// so the remote is on a link of this host, or on this host.
	AttachmentOnLink
	// AttachmentGateway: every path of the route goes through another router.
	AttachmentGateway
	// AttachmentLinkLocalGateway: the route names its next router by an IPv6
	// Link-Local address, which can be the remote's own: 2001:db8::2 via fe80::2
	// is the remote itself or a router in front of it. RemoteRoute.Gateways holds
	// every such address, so a caller that knows a Link-Local address of the
	// remote can tell.
	AttachmentLinkLocalGateway
	// AttachmentAmbiguous: the route goes through a gateway of the other address
	// family that is no Link-Local address. It can be the remote itself, and
	// nothing in the route tells.
	AttachmentAmbiguous
)

// LinkLocalGateway is one IPv6 Link-Local gateway of a route. The address means
// nothing without the device whose link it is on.
type LinkLocalGateway struct {
	Address netip.Addr
	Device  string
}

// RemoteRoute is what the route to a remote address shows. Gateways is set for
// AttachmentLinkLocalGateway alone. A reader's answer is immutable.
type RemoteRoute struct {
	Attachment Attachment
	Gateways   []LinkLocalGateway
}

// AttachmentReader looks up the route a connection from local to remote takes.
// An invalid or unspecified local leaves the source to the kernel. An error is
// not an answer: the reader then returns the zero RemoteRoute.
type AttachmentReader func(local, remote netip.Addr) (RemoteRoute, error)

// ErrAttachmentNotRegistered is the answer of ReadAttachment in a build or on a
// platform where no package registered a reader.
var ErrAttachmentNotRegistered = errors.New("no route lookup is registered: this build or platform has no kernel interface backend")

var attachment struct {
	sync.Mutex
	read AttachmentReader
}

// RegisterAttachmentReader installs the one reader. The kernel interface backend
// calls it from its init(), so this package imports no plugin. A second
// registration, or a nil reader, is a build defect.
func RegisterAttachmentReader(read AttachmentReader) {
	if read == nil {
		panic("BUG: attachment reader registered as nil")
	}
	attachment.Lock()
	defer attachment.Unlock()
	if attachment.read != nil {
		panic("BUG: attachment reader registered twice")
	}
	attachment.read = read
}

// ReadAttachment looks up the route a connection from local to remote takes,
// through the registered reader. It asks the kernel, so it belongs at a session boundary or on a worker that paces
// its lookups, never on a per-message path. Safe for concurrent use.
func ReadAttachment(local, remote netip.Addr) (RemoteRoute, error) {
	attachment.Lock()
	read := attachment.read
	attachment.Unlock()
	if read == nil {
		return RemoteRoute{}, ErrAttachmentNotRegistered
	}
	return read(local, remote)
}
