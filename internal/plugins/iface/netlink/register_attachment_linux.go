// Design: docs/architecture/bgp/interface-event-reactions.md -- how a session learns whether its peer is behind a gateway
// Related: attachment_linux.go -- readKernelAttachment, the reader installed here

//go:build linux

package ifacenetlink

import "github.com/ze-software/ze/internal/core/network"

func init() {
	// BGP asks whether a peer is behind a gateway through internal/core/network,
	// never by importing this package. The lookup needs no interface config.
	network.RegisterAttachmentReader(readKernelAttachment)
}
