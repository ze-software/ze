// Design: docs/research/vpp-deployment-reference.md -- the network namespace of VPP's process
// Related: process_peer_netns.go -- the comparison under test
package vpp

import (
	"errors"
	"testing"
)

// namespaceTestDescriptor is a process whose namespaces are known. atRead runs when they are read.
type namespaceTestDescriptor struct {
	peerTestDescriptor
	peer, own networkNamespaceIdentity
	unread    error
	atRead    func(d *namespaceTestDescriptor)
}

func (d *namespaceTestDescriptor) networkNamespaces() (peer, own networkNamespaceIdentity, err error) {
	if d.atRead != nil {
		d.atRead(d)
	}
	return d.peer, d.own, d.unread
}

// namespaceTestConnection is an API connection to the process peer.
type namespaceTestConnection struct {
	recordingConnection
	peer *processWitness
}

func (c *namespaceTestConnection) processPeer() *processWitness { return c.peer }

func namespaceTestConnector(t *testing.T, descriptor processDescriptor) *Connector {
	t.Helper()
	witness, err := newProcessWitness(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := witness.release(); err != nil {
			t.Error(err)
		}
	})
	connector := NewConnector("/namespace/api.sock")
	connector.conn, connector.connected, connector.generation = &namespaceTestConnection{peer: witness}, true, 7
	return connector
}

// VALIDATES: AC-25. Two namespaces are the same only when device and inode agree, and every
// failure to read either one, or to see the process alive after the read, is "unknown" with a
// reason.
// PREVENTS: Linux devices made for the ports of a VPP that Ze only guesses to be in its own
// namespace, where BGP would then listen on nothing.
// MUTATION: comparing the inode alone turns "another device" red. Removing the check of Exited
// turns "the process ended during the read" red.
func TestPeerNetworkNamespaceIsSameOnlyWhenProven(t *testing.T) {
	own := networkNamespaceIdentity{device: 4, inode: 40}
	unreadable := errors.New("not permitted")
	identity := processIdentity{device: 1, inode: 17}
	for _, tt := range []struct {
		name       string
		descriptor processDescriptor
		want       PeerNetworkNamespace
		cause      error
	}{
		{name: "same", descriptor: &namespaceTestDescriptor{peer: own, own: own}, want: PeerNetworkNamespaceSame},
		{name: "another inode", descriptor: &namespaceTestDescriptor{peer: networkNamespaceIdentity{device: 4, inode: 41}, own: own}, want: PeerNetworkNamespaceOther},
		{name: "another device", descriptor: &namespaceTestDescriptor{peer: networkNamespaceIdentity{device: 5, inode: 40}, own: own}, want: PeerNetworkNamespaceOther},
		{name: "not readable", descriptor: &namespaceTestDescriptor{peer: own, own: own, unread: unreadable}, cause: unreadable},
		{name: "no identity", descriptor: &namespaceTestDescriptor{}},
		{name: "the process ended during the read", descriptor: &namespaceTestDescriptor{peer: own, own: own,
			atRead: func(d *namespaceTestDescriptor) { d.dead = true }}},
		{name: "the process cannot be observed", descriptor: &namespaceTestDescriptor{peer: own, own: own,
			atRead: func(d *namespaceTestDescriptor) { d.failure = unreadable }}, cause: unreadable},
		{name: "no reader on this system", descriptor: &peerTestDescriptor{identity: identity}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if descriptor, ok := tt.descriptor.(*namespaceTestDescriptor); ok {
				descriptor.identity = identity
			}
			got, err := namespaceTestConnector(t, tt.descriptor).PeerNetworkNamespace(7)
			if got != tt.want {
				t.Errorf("answer %v, want %v (reason %v)", got, tt.want, err)
			}
			if (err != nil) != (tt.want == PeerNetworkNamespaceUnknown) {
				t.Errorf("answer %v came with reason %v", got, err)
			}
			if tt.cause != nil && !errors.Is(err, tt.cause) {
				t.Errorf("reason %v lost its cause %v", err, tt.cause)
			}
		})
	}
}

// VALIDATES: a question about a connection that was replaced is refused, not answered for the VPP
// that is there now.
// PREVENTS: a decision about one VPP taken from the namespace of the next.
// MUTATION: ignoring generation in PeerNetworkNamespace.
func TestPeerNetworkNamespaceRefusesAnotherGeneration(t *testing.T) {
	own := networkNamespaceIdentity{device: 4, inode: 40}
	descriptor := &namespaceTestDescriptor{peer: own, own: own}
	descriptor.identity = processIdentity{device: 1, inode: 17}
	got, err := namespaceTestConnector(t, descriptor).PeerNetworkNamespace(6)
	if got != PeerNetworkNamespaceUnknown {
		t.Errorf("answer %v for a replaced connection", got)
	}
	if !errors.Is(err, errVppGenerationChanged) {
		t.Errorf("reason %v", err)
	}
}
