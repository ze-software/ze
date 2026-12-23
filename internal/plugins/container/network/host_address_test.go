// Design: docs/architecture/container/network.md -- the address overlap check

package network

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- the address of a member of a named
// instance does not overlap a container network, and the same address on an interface of
// the default instance does. Membership that cannot be read is the finding an interface
// list that cannot be read gives.
// PREVENTS: an operator told to renumber a network that no route of the default instance
// conflicts with.
//
// MUTATION: call listHostInterfaces in answerAddressOverlapLearned.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	m := newManager()
	m.receive(newFakeEngine())
	if err := m.apply(t.Context(), mustParse(t, `{"network":{"lan":{"prefix":["192.0.2.0/24"]}}}`)); err != nil {
		t.Fatalf("apply: %v", err)
	}
	previousHost, previousLinks := listHostInterfaces, listInstanceLinks
	t.Cleanup(func() { listHostInterfaces, listInstanceLinks = previousHost, previousLinks })
	address := []netip.Addr{netip.MustParseAddr("192.0.2.50")}
	listHostInterfaces = func() ([]hostInterface, error) {
		return []hostInterface{{index: 7, name: "member", addrs: address}, {index: 8, name: "outside", addrs: address}}, nil
	}

	listInstanceLinks = func() (map[int]struct{}, error) { return map[int]struct{}{7: {}}, nil }
	findings, err := m.answerAddressOverlapLearned()
	if err != nil || len(findings) != 1 || !strings.Contains(findings[0].Message, "outside") {
		t.Errorf("findings = %+v, error %v, want one that names outside", findings, err)
	}

	listInstanceLinks = func() (map[int]struct{}, error) { return nil, errors.New("no rules") }
	findings, err = m.answerAddressOverlapLearned()
	if err != nil || len(findings) != 1 || !strings.Contains(findings[0].Message, "no rules") {
		t.Errorf("findings = %+v, error %v, want one that gives the cause", findings, err)
	}
}
