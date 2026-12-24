// Design: docs/research/vpp-deployment-reference.md -- the network namespace of VPP's process
// Related: process_peer.go -- the retained process this asks about
// Related: process_peer_netns_linux.go -- the kernel's answer
package vpp

import (
	"errors"
	"io"
)

// PeerNetworkNamespace says how the network namespace of the process behind VPP's API socket
// relates to the one Ze runs in. The zero value is "Ze cannot tell".
type PeerNetworkNamespace uint8

const (
	// PeerNetworkNamespaceUnknown always comes with an error that says why. It is an answer of
	// its own: a caller MUST NOT read it as either of the others.
	PeerNetworkNamespaceUnknown PeerNetworkNamespace = iota
	PeerNetworkNamespaceSame
	PeerNetworkNamespaceOther
)

func (n PeerNetworkNamespace) String() string {
	switch n {
	case PeerNetworkNamespaceSame:
		return "same"
	case PeerNetworkNamespaceOther:
		return "other"
	case PeerNetworkNamespaceUnknown:
	}
	return "unknown"
}

// networkNamespaceIdentity is the device and inode of a namespace file. Two files that agree on
// both are one namespace, whatever their paths. Its zero value is invalid.
type networkNamespaceIdentity struct{ device, inode uint64 }

// networkNamespaceReader is a processDescriptor that can read the network namespace of its
// process, and the one Ze runs in. A descriptor without it gives the answer "unknown", so on a
// system other than Linux, where Ze captures no process, there is nothing to implement.
type networkNamespaceReader interface {
	networkNamespaces() (peer, own networkNamespaceIdentity, err error)
}

// networkNamespace compares the two namespaces. The process MUST still run after the read: once
// it is gone, its PID can name another process, and what was read says nothing about it.
func (w *processWitness) networkNamespace() (PeerNetworkNamespace, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.references == 0 {
		return PeerNetworkNamespaceUnknown, io.ErrClosedPipe
	}
	reader, ok := w.descriptor.(networkNamespaceReader)
	if !ok {
		return PeerNetworkNamespaceUnknown, errors.New("vpp: this system gives no network namespace for the VPP process")
	}
	peer, own, err := reader.networkNamespaces()
	if err != nil {
		return PeerNetworkNamespaceUnknown, err
	}
	if peer.inode == 0 {
		return PeerNetworkNamespaceUnknown, errors.New("vpp: the kernel gave no identity for the network namespace of the VPP process")
	}
	if own.inode == 0 {
		return PeerNetworkNamespaceUnknown, errors.New("vpp: the kernel gave no identity for the network namespace of Ze")
	}
	exited, err := w.descriptor.Exited()
	if err != nil {
		return PeerNetworkNamespaceUnknown, err
	}
	if exited {
		return PeerNetworkNamespaceUnknown, errors.New("vpp: the VPP process ended while Ze read its network namespace")
	}
	if peer == own {
		return PeerNetworkNamespaceSame, nil
	}
	return PeerNetworkNamespaceOther, nil
}

// PeerNetworkNamespace says whether the VPP of this connection runs in Ze's own network
// namespace. It asks about the process that owns the API socket, and not about the namespace
// VPP is told to put its Linux devices in. The error is nil for "same" and "other", and is the
// reason for "unknown".
//
// Ze's own namespace is the one of the thread that asks, so the caller MUST NOT be a worker that
// entered another one. It makes no request to VPP and does not wait for it. Safe for concurrent
// use.
func (c *Connector) PeerNetworkNamespace(generation uint64) (PeerNetworkNamespace, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	witness, err := c.processForGenerationLocked(generation)
	if err != nil {
		return PeerNetworkNamespaceUnknown, err
	}
	return witness.networkNamespace()
}
