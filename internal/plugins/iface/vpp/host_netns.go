// Design: docs/research/vpp-deployment-reference.md -- the network namespace of the LCP TAPs
// Overview: host_side.go -- the Linux side of an interface, which goes where this file says
// Related: lcp_netns.go -- compareNetns, which this decision rests on
// Detail: host_netns_linux.go -- the worker that enters a namespace

package ifacevpp

import (
	"errors"
	"fmt"

	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// pairPlaceKind says where VPP puts the Linux device of a pair, as Ze sees it.
type pairPlaceKind uint8

const (
	// placeUndecided is the zero value: nobody asked yet.
	placeUndecided pairPlaceKind = iota
	// placeOwn is the namespace Ze runs in, by its name or with no name.
	placeOwn
	// placeNamed is another namespace, which Ze can open by its name.
	placeNamed
	// placeUnopened has a name, and Ze cannot open it.
	placeUnopened
	// placeElsewhere is the namespace of a VPP that runs in another one than Ze.
	placeElsewhere
	// placeUnknown is the namespace of a VPP of which Ze cannot tell where it runs.
	placeUnknown
)

// pairPlace is where a pair goes. netns is the name of the namespace, and empty
// when VPP uses its own. reason says why for placeUnopened and placeUnknown.
type pairPlace struct {
	kind   pairPlaceKind
	netns  string
	reason error
}

// reachable reports whether Ze can look at the devices of the namespace and
// change them.
func (p pairPlace) reachable() bool { return p.kind == placeOwn || p.kind == placeNamed }

// entry is the namespace a worker enters to reach the device. It is empty for
// the one Ze runs in, which needs no entering, whatever its name.
func (p pairPlace) entry() string {
	if p.kind == placeNamed {
		return p.netns
	}
	return ""
}

// side is the place as the interface component knows it.
func (p pairPlace) side() iface.HostSidePlace {
	switch p.kind {
	case placeOwn:
		return iface.HostSideOwnNamespace
	case placeNamed:
		return iface.HostSideNamedNamespace
	case placeUndecided, placeUnopened, placeElsewhere, placeUnknown:
	}
	return iface.HostSideOutOfReach
}

// The seams to Linux and to the VPP process. A unit test replaces them, because
// the kernel gives the answers only to a Linux process with the right to enter a
// namespace.
var (
	// openHostNetns answers nil when Ze can enter the namespace called name.
	openHostNetns = func(name string) error {
		return inHostNetns(name, func() error { return nil })
	}

	// lookHostDevice looks for a Linux device by its name, in the namespace called
	// netns, or in Ze's own for an empty one. found is false with a nil error only
	// when the kernel said that there is no such device.
	lookHostDevice = func(netns, name string) (index int, found bool, err error) {
		err = inHostNetns(netns, func() (failure error) {
			index, found, failure = hostDevice(name)
			return failure
		})
		return index, found, err
	}

	// writeHostSetting writes net.ipv6.conf.<device>.<leaf> in the namespace called
	// netns, or in Ze's own for an empty one, and reads it back.
	writeHostSetting = func(netns, device, leaf, value string) error {
		return inHostNetns(netns, func() error { return setHostIPv6(device, leaf, value) })
	}

	// downHostDevice sets the Linux device called name administratively down in
	// the namespace called netns, or in Ze's own for an empty one. wasUp is true
	// when the device existed and was administratively up before this call.
	downHostDevice = func(netns, name string) (wasUp bool, err error) {
		err = inHostNetns(netns, func() (failure error) {
			wasUp, failure = hostDeviceDown(name)
			return failure
		})
		return wasUp, err
	}

	// vppPeerNetns says whether the connected VPP process runs in Ze's namespace.
	vppPeerNetns = func() (vppcomp.PeerNetworkNamespace, error) {
		connector := vppcomp.GetActiveConnector()
		if connector == nil {
			return vppcomp.PeerNetworkNamespaceUnknown, fmt.Errorf("ifacevpp: %w", iface.ErrBackendNotReady)
		}
		generation, err := connector.ConnectionGeneration()
		if err != nil {
			return vppcomp.PeerNetworkNamespaceUnknown, err
		}
		return connector.PeerNetworkNamespace(generation)
	}
)

// decidePairPlace says where VPP would put a new pair, for the configured
// vpp.lcp.netns. An error means that VPP did not answer. An answer Ze cannot use
// gives placeUnknown, never Ze's own namespace.
func (b *vppBackendImpl) decidePairPlace(configured string) (pairPlace, error) {
	if configured != "" {
		return namedPlace(configured), nil
	}
	reported, err := b.defaultLCPNetns()
	if unanswered(err) {
		return pairPlace{}, err
	}
	if err != nil {
		return pairPlace{kind: placeUnknown, reason: err}, nil //nolint:nilerr // The answer carries the reason.
	}
	if reported != "" {
		return namedPlace(reported), nil
	}
	return processPlace(), nil
}

// defaultLCPNetns asks VPP for its default LCP namespace, which a file Ze does
// not write can give it. It is empty when VPP has none.
func (b *vppBackendImpl) defaultLCPNetns() (string, error) {
	reply := &lcp.LcpDefaultNsGetReply{}
	if err := b.ch.SendRequest(&lcp.LcpDefaultNsGet{}).ReceiveReply(reply); err != nil {
		return "", fmt.Errorf("ifacevpp: read the default LCP namespace of VPP: %w", err)
	}
	name := trimCString(reply.Netns)
	// The name becomes a path, so it passes the check of a configured one first.
	if err := vppcomp.ValidateLCPNetns(name); err != nil {
		return "", fmt.Errorf("ifacevpp: VPP has a default LCP namespace Ze cannot use: %w", err)
	}
	return name, nil
}

// namedPlace says how Ze reaches the namespace called name. A comparison Ze
// cannot make says nothing about whether it can open the namespace, so that is
// asked by itself.
func namedPlace(name string) pairPlace {
	if relation, err := compareNetns(name); err == nil {
		if relation == netnsOwn {
			return pairPlace{kind: placeOwn, netns: name}
		}
	}
	if err := openHostNetns(name); err != nil {
		return pairPlace{kind: placeUnopened, netns: name, reason: err}
	}
	return pairPlace{kind: placeNamed, netns: name}
}

// processPlace says where a VPP that names no namespace puts a pair: in its own.
// Under exec, VPP is Ze's child in Ze's own namespace; under systemd, a unit
// drop-in can place VPP in another network namespace, so Ze checks the peer
// namespace.
func processPlace() pairPlace {
	if method, active := getActiveVPPStartMethod(); active {
		if method == vppcomp.StartMethodExec {
			return pairPlace{kind: placeOwn}
		}
	}
	relation, err := vppPeerNetns()
	switch relation {
	case vppcomp.PeerNetworkNamespaceSame:
		return pairPlace{kind: placeOwn}
	case vppcomp.PeerNetworkNamespaceOther:
		return pairPlace{kind: placeElsewhere}
	case vppcomp.PeerNetworkNamespaceUnknown:
	}
	if err == nil {
		err = errors.New("ifacevpp: the network namespace of the VPP process is not known")
	}
	return pairPlace{kind: placeUnknown, reason: err}
}

// currentPairPlace answers the place this apply settled, and settles it when no
// apply did.
func (b *vppBackendImpl) currentPairPlace(configured string) (pairPlace, error) {
	if place := b.hostSides.currentPlace(); place.kind != placeUndecided {
		return place, nil
	}
	place, err := b.decidePairPlace(configured)
	if err != nil {
		return pairPlace{}, err
	}
	b.hostSides.setPlace(place)
	return place, nil
}

// placeOfPair answers where a pair is that VPP holds in the namespace called
// netns, which is empty for VPP's own.
func (b *vppBackendImpl) placeOfPair(netns, configured string) (pairPlace, error) {
	current, err := b.currentPairPlace(configured)
	if err != nil {
		return pairPlace{}, err
	}
	if current.netns == netns {
		return current, nil
	}
	if netns == "" {
		return processPlace(), nil
	}
	return namedPlace(netns), nil
}
