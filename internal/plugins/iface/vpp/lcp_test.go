// Design: docs/research/vpp-deployment-reference.md -- the Linux side of a VPP interface

package ifacevpp

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// pairVPP is a VPP with the linux-cp plugin beside a Linux host. It makes and
// deletes pairs, and answers which it holds, as VPP v26.06 does: it never looks
// whether a Linux device has the name.
type pairVPP struct {
	progChannel
	pairs map[interface_types.InterfaceIndex]lcp.LcpItfPairDetails
	// devices are the Linux devices Ze finds where it looks: name to index.
	devices map[string]int
	// hidden puts the device of a new pair where Ze does not look.
	hidden bool
	// addError and deleteError are the answers to the two pair requests.
	addError, deleteError error
	// noPlugin is a VPP that has no pair request.
	noPlugin bool
	// addressed are the interfaces that hold an address.
	addressed map[interface_types.InterfaceIndex]bool
	synced    int
	written   []string
}

const (
	pairPort   interface_types.InterfaceIndex = 1
	pairVLAN   interface_types.InterfaceIndex = 2
	pairDummy  interface_types.InterfaceIndex = 3
	pairBond   interface_types.InterfaceIndex = 4
	pairTunnel interface_types.InterfaceIndex = 5
)

// newPairVPP answers a VPP that Ze started, with an interface of each kind, and a
// backend connected to it. Its TAPs go in the namespace Ze runs in.
func newPairVPP(t *testing.T, settings vppcomp.LCPSettings) (*pairVPP, *vppBackendImpl) {
	t.Helper()
	settings.Enabled, settings.AutoSubint = true, true
	withLCPSettings(t, settings)
	vpp := &pairVPP{
		pairs:     map[interface_types.InterfaceIndex]lcp.LcpItfPairDetails{},
		devices:   map[string]int{},
		addressed: map[interface_types.InterfaceIndex]bool{},
	}
	vpp.swDetails = []interfaces.SwInterfaceDetails{
		{SwIfIndex: pairPort, SupSwIfIndex: uint32(pairPort), InterfaceName: "eth0", InterfaceDevType: "dpdk"},
		{SwIfIndex: pairVLAN, SupSwIfIndex: uint32(pairPort), InterfaceName: "eth0.100", Type: interface_types.IF_API_TYPE_SUB},
		{SwIfIndex: pairDummy, SupSwIfIndex: uint32(pairDummy), InterfaceName: "loop0", InterfaceDevType: vppDevClassLoopback, Tag: madeTagPrefix + "dum0"},
		{SwIfIndex: pairBond, SupSwIfIndex: uint32(pairBond), InterfaceName: "BondEthernet0", InterfaceDevType: iface.TypeBond, Tag: madeTagPrefix + "bond0"},
		{SwIfIndex: pairTunnel, SupSwIfIndex: uint32(pairTunnel), InterfaceName: "ipip0", InterfaceDevType: vppDevClassIPIP, Tag: madeTagPrefix + "tun0"},
	}
	b := &vppBackendImpl{ch: vpp, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	for name, index := range map[string]interface_types.InterfaceIndex{
		"eth0": pairPort, "eth0.100": pairVLAN, "dum0": pairDummy, "bond0": pairBond, "tun0": pairTunnel,
	} {
		b.names.Add(name, uint32(index), name)
	}
	b.recordMade("dum0")
	b.recordMade("bond0")
	b.recordMade("tun0")

	stream, look, open, write, sync, method, peer := newLCPQueryStream, lookHostDevice, openHostNetns, writeHostSetting, syncLCPPairs, getActiveVPPStartMethod, vppPeerNetns
	t.Cleanup(func() {
		newLCPQueryStream, lookHostDevice, openHostNetns, writeHostSetting = stream, look, open, write
		syncLCPPairs, getActiveVPPStartMethod, vppPeerNetns = sync, method, peer
	})
	newLCPQueryStream = func(ctx context.Context) (api.Stream, error) {
		return &pairStream{ctx: ctx, vpp: vpp}, nil
	}
	lookHostDevice = func(_, name string) (int, bool, error) {
		index, found := vpp.devices[name]
		return index, found, nil
	}
	openHostNetns = func(string) error { return nil }
	writeHostSetting = func(netns, device, leaf, value string) error {
		vpp.written = append(vpp.written, strings.Join([]string{netns, device, leaf, value}, " "))
		return nil
	}
	syncLCPPairs = func(context.Context) error { vpp.synced++; return nil }
	getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodExec, true }
	vppPeerNetns = func() (vppcomp.PeerNetworkNamespace, error) {
		t.Error("Ze asked where a VPP it started runs")
		return vppcomp.PeerNetworkNamespaceUnknown, errors.New("not asked for")
	}
	return vpp, b
}

func (v *pairVPP) SendRequest(msg api.Message) api.RequestCtx {
	req, isPair := msg.(*lcp.LcpItfPairAddDel)
	if !isPair {
		return v.progChannel.SendRequest(msg)
	}
	v.requests = append(v.requests, msg)
	if !req.IsAdd {
		return pairAnswer{v.remove(req.SwIfIndex)}
	}
	return pairAnswer{v.add(req)}
}

func (v *pairVPP) add(req *lcp.LcpItfPairAddDel) error {
	if v.addError != nil {
		return v.addError
	}
	if _, paired := v.pairs[req.SwIfIndex]; paired {
		return api.VALUE_EXIST
	}
	linuxIndex := 100 + int(req.SwIfIndex)
	v.pairs[req.SwIfIndex] = lcp.LcpItfPairDetails{PhySwIfIndex: req.SwIfIndex, HostSwIfIndex: req.SwIfIndex + 50,
		VifIndex: uint32(linuxIndex), HostIfName: req.HostIfName, HostIfType: req.HostIfType, Netns: req.Netns}
	if !v.hidden {
		v.devices[req.HostIfName] = linuxIndex
	}
	return nil
}

func (v *pairVPP) remove(index interface_types.InterfaceIndex) error {
	if v.deleteError != nil {
		return v.deleteError
	}
	pair, paired := v.pairs[index]
	if !paired {
		return api.INVALID_SW_IF_INDEX
	}
	delete(v.pairs, index)
	if v.devices[pair.HostIfName] == int(pair.VifIndex) {
		delete(v.devices, pair.HostIfName)
	}
	return nil
}

func (v *pairVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	dump, isAddress := msg.(*ip.IPAddressDump)
	if !isAddress {
		return v.progChannel.SendMultiRequest(msg)
	}
	return &pairAddresses{left: !dump.IsIPv6 && v.addressed[dump.SwIfIndex]}
}

func (v *pairVPP) CheckCompatiblity(...api.Message) error {
	if v.noPlugin {
		return &api.CompatibilityError{}
	}
	return nil
}

// adds answers the requests for a new pair that VPP got.
func (v *pairVPP) adds() []*lcp.LcpItfPairAddDel { return v.pairRequests(true) }

func (v *pairVPP) deletes() []*lcp.LcpItfPairAddDel { return v.pairRequests(false) }

func (v *pairVPP) pairRequests(add bool) []*lcp.LcpItfPairAddDel {
	var asked []*lcp.LcpItfPairAddDel
	for _, msg := range v.requests {
		if req, isPair := msg.(*lcp.LcpItfPairAddDel); isPair && req.IsAdd == add {
			asked = append(asked, req)
		}
	}
	return asked
}

type pairAnswer struct{ err error }

func (a pairAnswer) ReceiveReply(api.Message) error { return a.err }

type pairAddresses struct{ left bool }

func (a *pairAddresses) ReceiveReply(msg api.Message) (bool, error) {
	if !a.left {
		return true, nil
	}
	a.left = false
	if details, ok := msg.(*ip.IPAddressDetails); ok {
		details.Prefix = ip_types.AddressWithPrefix{Address: ip_types.Address{Af: ip_types.ADDRESS_IP4}, Len: 24}
	}
	return false, nil
}

// pairStream answers a read of one pair or of every pair.
type pairStream struct {
	lcpQueryStream
	vpp *pairVPP
}

func (s *pairStream) SendMsg(msg api.Message) error {
	req, ok := msg.(*lcp.LcpItfPairGetV2)
	if !ok {
		return errors.New("the stream got another request than the read of a pair")
	}
	s.messages, s.received = nil, 0
	if req.SwIfIndex == ^interface_types.InterfaceIndex(0) {
		for _, index := range slices.Sorted(maps.Keys(s.vpp.pairs)) {
			details := s.vpp.pairs[index]
			s.messages = append(s.messages, &details)
		}
		s.messages = append(s.messages, &lcp.LcpItfPairGetReply{Cursor: ^uint32(0)})
		return nil
	}
	details, paired := s.vpp.pairs[req.SwIfIndex]
	if !paired {
		s.messages = []api.Message{&lcp.LcpItfPairGetV2Reply{Retval: int32(api.INVALID_SW_IF_INDEX), Cursor: ^uint32(0)}}
		return nil
	}
	s.messages = []api.Message{&details, validLCPReply()}
	return nil
}

// pairRequest is the request of the apply for one of the interfaces of newPairVPP.
func pairRequest(name string) iface.HostSideRequest {
	req := iface.HostSideRequest{Interface: name, Configured: name, HostName: name}
	switch name {
	case "eth0":
		req.Kind = iface.HostSidePort
	case "eth0.100":
		req.Kind, req.Parent = iface.HostSideVLAN, "eth0"
	case "tun0":
		req.Kind = iface.HostSideTunnel
	default:
		req.Kind = iface.HostSideOwned
	}
	return req
}

func prepare(t *testing.T, b *vppBackendImpl) {
	t.Helper()
	if err := b.PrepareHostSides(); err != nil {
		t.Fatalf("PrepareHostSides: %v", err)
	}
}

func ensure(t *testing.T, b *vppBackendImpl, name string) iface.HostSideResult {
	t.Helper()
	result, err := b.EnsureHostSide(pairRequest(name))
	if err != nil {
		t.Fatalf("EnsureHostSide(%s): %v", name, err)
	}
	return result
}

// faultOf answers the reason recorded for ze doctor, and "" for none.
func faultOf(b *vppBackendImpl, configured string) string {
	for _, fault := range b.hostSides.sortedFaults() {
		if fault.configured == configured {
			return fault.cause.Error()
		}
	}
	return ""
}

// TestSetupLCPPairHostType covers the Linux device of each kind of interface.
//
// VALIDATES: AC-17 -- a tunnel that carries no Ethernet gets a TUN, and every
// other interface a TAP.
// PREVENTS: a TAP asked for on a GRE, IPIP or WireGuard tunnel, which VPP refuses.
// MUTATION: red when pairHostType answers TAP for everything.
func TestSetupLCPPairHostType(t *testing.T) {
	const tap, tun = lcp.LCP_API_ITF_HOST_TAP, lcp.LCP_API_ITF_HOST_TUN
	for _, tc := range []struct {
		title, name, class string
		gre                gre.GreTunnelType
		want               lcp.LcpItfHostType
	}{
		{title: "port", name: "eth0", want: tap},
		{title: "dummy", name: "dum0", want: tap},
		{title: "bond", name: "bond0", want: tap},
		{title: "ipip", name: "tun0", class: vppDevClassIPIP, want: tun},
		{title: "wireguard", name: "tun0", class: vppDevClassWireguard, want: tun},
		{title: "gre", name: "tun0", class: vppDevClassGRE, gre: gre.GRE_API_TUNNEL_TYPE_L3, want: tun},
		{title: "gretap", name: "tun0", class: vppDevClassGRE, gre: gre.GRE_API_TUNNEL_TYPE_TEB, want: tap},
		{title: "vxlan", name: "tun0", class: vppDevClassVxlan, want: tap},
	} {
		t.Run(tc.title, func(t *testing.T) {
			vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
			vpp.swDetails[pairTunnel-1].InterfaceDevType = tc.class
			vpp.greDetails = []gre.GreTunnelDetails{{Tunnel: gre.GreTunnel{SwIfIndex: pairTunnel, Type: tc.gre}}}
			prepare(t, b)
			result := ensure(t, b, tc.name)
			if want := (iface.HostSideResult{Place: iface.HostSideOwnNamespace, Made: true, HostName: tc.name}); result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			asked := vpp.adds()
			if len(asked) != 1 {
				t.Fatalf("VPP got %d requests for a pair, want 1", len(asked))
			}
			if asked[0].HostIfType != tc.want {
				t.Errorf("host type = %s, want %s", asked[0].HostIfType, tc.want)
			}
		})
	}
}

// TestSetupLCPPairKeepsForeignPairOnPort covers a pair an operator made by hand.
//
// VALIDATES: AC-8 -- on a port Ze uses it under its own name and never deletes it.
// On a tunnel, which Ze made, another name is refused and leaves the tunnel as it is.
// PREVENTS: PPPoE losing its device when Ze is upgraded.
// MUTATION: red when keepPair records the pair of a port as Ze's.
func TestSetupLCPPairKeepsForeignPairOnPort(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	vpp.pairs[pairPort] = lcp.LcpItfPairDetails{PhySwIfIndex: pairPort, VifIndex: 42, HostIfName: "ppp-wan"}
	vpp.pairs[pairTunnel] = lcp.LcpItfPairDetails{PhySwIfIndex: pairTunnel, VifIndex: 43, HostIfName: "by-hand"}
	vpp.devices["ppp-wan"], vpp.devices["by-hand"] = 42, 43
	prepare(t, b)

	if got, want := ensure(t, b, "eth0"), (iface.HostSideResult{Place: iface.HostSideOwnNamespace, HostName: "ppp-wan", Foreign: true}); got != want {
		t.Errorf("port: result = %+v, want %+v", got, want)
	}
	if removed, err := b.RemoveHostSide("eth0"); err != nil || removed {
		t.Errorf("RemoveHostSide = %t, %v, want the pair left alone", removed, err)
	}
	if err := b.WriteHostSideSetting("eth0", "autoconf", "0"); err == nil {
		t.Error("Ze wrote a setting of a device it did not make")
	}
	if got := ensure(t, b, "tun0"); got.Place != iface.HostSideNone {
		t.Errorf("tunnel: result = %+v, want no Linux side", got)
	}
	if reason := faultOf(b, "tun0"); !strings.Contains(reason, "by-hand") {
		t.Errorf("tunnel: reason = %q, want the name of the pair", reason)
	}
	if sent := len(vpp.adds()) + len(vpp.deletes()); sent != 0 {
		t.Errorf("VPP got %d pair requests, want none", sent)
	}
}

// TestPairNameInUse covers a Linux device that has the name a pair would get.
//
// VALIDATES: AC-24 -- no request, no error, and the reason for ze doctor, whatever
// the kind. The device of the interface's own pair is no name in use.
// PREVENTS: VPP joining a TAP of somebody else, or taking a device of the host.
// MUTATION: red for each kind when makePair does not call lookBeforePair, and in
// "another index" when confirmPair compares the name alone.
func TestPairNameInUse(t *testing.T) {
	for _, name := range []string{"eth0", "eth0.100", "tun0", "dum0", "bond0"} {
		t.Run(name, func(t *testing.T) {
			vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
			prepare(t, b)
			if name == "eth0.100" {
				ensure(t, b, "eth0")
				vpp.requests = nil
			}
			vpp.devices[name] = 7
			if result := ensure(t, b, name); result != (iface.HostSideResult{}) {
				t.Errorf("result = %+v, want no Linux side", result)
			}
			if asked := vpp.adds(); len(asked) != 0 {
				t.Errorf("VPP got %d requests for a pair, want none", len(asked))
			}
			if reason := faultOf(b, name); !strings.Contains(reason, `"`+name+`" (index 7) already exists`) {
				t.Errorf("reason = %q, want the device that has the name", reason)
			}
		})
	}
	t.Run("own pair", func(t *testing.T) {
		vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
		prepare(t, b)
		ensure(t, b, "eth0")
		prepare(t, b)
		if got, want := ensure(t, b, "eth0"), (iface.HostSideResult{Place: iface.HostSideOwnNamespace, HostName: "eth0"}); got != want {
			t.Errorf("second apply: result = %+v, want %+v", got, want)
		}
		if asked := vpp.adds(); len(asked) != 1 {
			t.Errorf("VPP got %d requests for a pair, want the first only", len(asked))
		}
		if reason := faultOf(b, "eth0"); reason != "" {
			t.Errorf("reason = %q, want none", reason)
		}
	})
	t.Run("another index", func(t *testing.T) {
		vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
		prepare(t, b)
		ensure(t, b, "eth0")
		vpp.devices["eth0"] = 7
		prepare(t, b)
		if got := ensure(t, b, "eth0"); got.Place != iface.HostSideOutOfReach {
			t.Errorf("result = %+v, want a Linux side out of reach", got)
		}
		if reason := faultOf(b, "eth0"); !strings.Contains(reason, "another device") {
			t.Errorf("reason = %q, want that the device is another one", reason)
		}
	})
	t.Run("new VLAN", func(t *testing.T) {
		vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
		prepare(t, b)
		vpp.devices["eth0.200"] = 7
		if err := b.RefuseVLANHostName("eth0", "eth0.200"); err != nil {
			t.Errorf("a VLAN on a port with no Linux side: %v", err)
		}
		ensure(t, b, "eth0")
		if err := b.RefuseVLANHostName("eth0", "eth0.200"); err == nil {
			t.Error("a VLAN whose name is in use was allowed on a port that has its Linux side")
		}
		if err := b.RefuseVLANHostName("eth0", "eth0.300"); err != nil {
			t.Errorf("a VLAN whose name is free: %v", err)
		}
	})
}

// TestNoPortPairOutsideReach covers the namespaces in which Ze cannot look.
//
// VALIDATES: AC-25 -- a port, a VLAN and a tunnel get no request there and no
// error, and a dummy and a bond ask as before.
// PREVENTS: a pair whose name Ze could not check, and an upgrade that takes the
// pair of a dummy away.
// MUTATION: red when makePair asks for a port in a place it cannot reach, and in
// "cannot tell" when processPlace answers placeOwn for an unknown namespace.
func TestNoPortPairOutsideReach(t *testing.T) {
	asks := func(t *testing.T, relation vppcomp.PeerNetworkNamespace, err error) {
		t.Helper()
		getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodSystemd, true }
		vppPeerNetns = func() (vppcomp.PeerNetworkNamespace, error) { return relation, err }
	}
	for _, tc := range []struct {
		title, netns string
		arrange      func(*testing.T)
		reason       bool // each port has a reason of its own
	}{
		{title: "VPP in another namespace", arrange: func(t *testing.T) { asks(t, vppcomp.PeerNetworkNamespaceOther, nil) }},
		{title: "cannot tell", arrange: func(t *testing.T) {
			asks(t, vppcomp.PeerNetworkNamespaceUnknown, errors.New("no such process"))
		}},
		{title: "a name that does not open", netns: "core", reason: true, arrange: func(t *testing.T) {
			netnsFixture(t, "")
			openHostNetns = func(string) error { return errors.New("no such file or directory") }
		}},
	} {
		t.Run(tc.title, func(t *testing.T) {
			vpp, b := newPairVPP(t, vppcomp.LCPSettings{Netns: tc.netns})
			tc.arrange(t)
			prepare(t, b)
			for _, name := range []string{"eth0", "eth0.100", "tun0"} {
				if result := ensure(t, b, name); result != (iface.HostSideResult{}) {
					t.Errorf("%s: result = %+v, want no Linux side", name, result)
				}
			}
			if asked := vpp.adds(); len(asked) != 0 {
				t.Errorf("VPP got %d requests for the pair of a port, want none", len(asked))
			}
			if reason := faultOf(b, "eth0"); (reason != "") != tc.reason {
				t.Errorf("reason of the port = %q, want one: %t", reason, tc.reason)
			}
			for _, name := range []string{"dum0", "bond0"} {
				if got, want := ensure(t, b, name), (iface.HostSideResult{Place: iface.HostSideOutOfReach, Made: true, HostName: name}); got != want {
					t.Errorf("%s: result = %+v, want %+v", name, got, want)
				}
			}
			for _, asked := range vpp.adds() {
				if asked.Netns != tc.netns {
					t.Errorf("request for %q names the namespace %q, want %q", asked.HostIfName, asked.Netns, tc.netns)
				}
			}
		})
	}
}

// TestPairInOtherNamespaceOfSameNameRemoved covers a namespace name that means one
// namespace to Ze and another one to a VPP in a container.
//
// VALIDATES: R-11 -- the pair of a port goes when its device is not where Ze
// looked, and that of a dummy stays and is reported.
// PREVENTS: a TAP nobody can use, taken for the Linux side of the port.
// MUTATION: red when settleNewPair does not call confirmPair.
func TestPairInOtherNamespaceOfSameNameRemoved(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{Netns: "dataplane"})
	netnsFixture(t, "", "dataplane")
	vpp.hidden = true
	prepare(t, b)

	if result := ensure(t, b, "eth0"); result != (iface.HostSideResult{}) {
		t.Errorf("port: result = %+v, want no Linux side", result)
	}
	if _, paired := vpp.pairs[pairPort]; paired {
		t.Error("VPP still has the pair of the port")
	}
	if reason := faultOf(b, "eth0"); !strings.Contains(reason, `there is none in the network namespace "dataplane"`) {
		t.Errorf("port: reason = %q, want where the device is missing", reason)
	}
	if got, want := ensure(t, b, "dum0"), (iface.HostSideResult{Place: iface.HostSideOutOfReach, Made: true, HostName: "dum0"}); got != want {
		t.Errorf("dummy: result = %+v, want %+v", got, want)
	}
	if _, paired := vpp.pairs[pairDummy]; !paired {
		t.Error("the pair of the dummy is gone")
	}
}

// TestPortForwardsWithoutTheRefusedPair covers a pair VPP does not make.
//
// VALIDATES: AC-23 -- a refusal leaves a port without a Linux side and fails a
// dummy. A VPP that does not answer fails both.
// PREVENTS: an upgrade that stops a router which forwards today.
// MUTATION: red when refusePair answers the error for a port.
func TestPortForwardsWithoutTheRefusedPair(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	prepare(t, b)
	vpp.addError = api.INVALID_ARGUMENT
	if result := ensure(t, b, "eth0"); result != (iface.HostSideResult{}) {
		t.Errorf("port: result = %+v, want no Linux side", result)
	}
	ensure(t, b, "eth0.100")
	faults := b.hostSides.sortedFaults()
	if len(faults) != 1 {
		t.Fatalf("%d faults, want that of the port", len(faults))
	}
	if !errors.Is(faults[0].cause, api.INVALID_ARGUMENT) {
		t.Errorf("reason = %v, want VPP's answer", faults[0].cause)
	}
	if !slices.Equal(faults[0].vlans, []string{"eth0.100"}) {
		t.Errorf("VLANs named with the port = %v, want eth0.100", faults[0].vlans)
	}
	if _, err := b.EnsureHostSide(pairRequest("dum0")); !errors.Is(err, api.INVALID_ARGUMENT) {
		t.Errorf("dummy: error = %v, want VPP's refusal", err)
	}
	vpp.addError = iface.ErrBackendTimeout
	if _, err := b.EnsureHostSide(pairRequest("eth0")); !errors.Is(err, iface.ErrBackendTimeout) {
		t.Errorf("port without an answer: error = %v, want the timeout", err)
	}
}

// TestNoPairRequestWithoutThePlugin covers a VPP without linux_cp_plugin.so.
//
// VALIDATES: AC-23 -- a port gets no request, and no reason of its own beside
// doctor-vpp-lcp-plugin.
// PREVENTS: one refused request and one finding for each port.
// MUTATION: red when makePair does not read pluginAbsent.
func TestNoPairRequestWithoutThePlugin(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	vpp.noPlugin = true
	prepare(t, b)
	if result := ensure(t, b, "eth0"); result != (iface.HostSideResult{}) {
		t.Errorf("result = %+v, want no Linux side", result)
	}
	if len(vpp.requests) != 0 {
		t.Errorf("VPP got %v, want nothing", messageNames(vpp.requests))
	}
	if reason := faultOf(b, "eth0"); reason != "" {
		t.Errorf("reason = %q, want none", reason)
	}
}

// TestRemoveLCPPairKeepsRecordUntilGone covers a delete that VPP refuses.
//
// VALIDATES: AC-19 -- the record stays until VPP has deleted the pair, so a later
// delete finds it. "No such pair" counts as deleted.
// PREVENTS: a TAP that stays because Ze forgot it.
// MUTATION: red when deletePair forgets the record before it reads the answer.
func TestRemoveLCPPairKeepsRecordUntilGone(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	prepare(t, b)
	ensure(t, b, "dum0")

	vpp.deleteError = api.INVALID_ARGUMENT
	if err := b.RemoveLCPPair("dum0"); !errors.Is(err, api.INVALID_ARGUMENT) {
		t.Fatalf("refused delete: error = %v, want VPP's answer", err)
	}
	if _, recorded := b.lcpHost("dum0"); !recorded {
		t.Fatal("a refused delete lost the record")
	}
	vpp.deleteError = nil
	if removed, err := b.RemoveHostSide("dum0"); err != nil || !removed {
		t.Fatalf("second delete = %t, %v, want the pair removed", removed, err)
	}

	ensure(t, b, "dum0")
	vpp.deleteError = api.INVALID_SW_IF_INDEX
	if removed, err := b.RemoveHostSide("dum0"); err != nil || removed {
		t.Errorf("delete of a pair VPP does not have = %t, %v, want no error and nothing removed", removed, err)
	}
	if _, recorded := b.lcpHost("dum0"); recorded {
		t.Error("the record of a pair VPP does not have stays")
	}
}

// TestUndoMakesAPairAgainAfterADeleteWithoutAnswer covers a VPP that deletes a pair
// and whose answer does not come.
//
// VALIDATES: AC-19 -- the undo asks VPP for the pair again.
// PREVENTS: a record of a pair that is gone, for which the undo makes nothing.
// MUTATION: red when deletePair does not call setUnread.
func TestUndoMakesAPairAgainAfterADeleteWithoutAnswer(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	prepare(t, b)
	ensure(t, b, "eth0")
	vpp.deleteError = iface.ErrBackendTimeout
	if _, err := b.RemoveHostSide("eth0"); !errors.Is(err, iface.ErrBackendTimeout) {
		t.Fatalf("RemoveHostSide = %v, want the timeout", err)
	}
	vpp.deleteError = nil
	if err := vpp.remove(pairPort); err != nil {
		t.Fatalf("VPP did not delete the pair: %v", err)
	}
	if got := ensure(t, b, "eth0"); !got.Made {
		t.Errorf("result = %+v, want a new pair", got)
	}
}

// TestDeleteInterfaceRemovesTheVLANPairsFirst covers the delete of an interface
// that has a VLAN, with a pair on each.
//
// VALIDATES: AC-19 -- the pair of the VLAN goes before that of its parent. A
// delete that fails brings both back, that of the parent first.
// PREVENTS: Linux deleting the device of the VLAN with the TAP of its parent, and
// linux-nl then deleting the VLAN in VPP.
// MUTATION: red when removePairs puts name before the sub-interfaces or leaves
// them out, and in "refused" when restorePairs keeps the order of the removal.
func TestDeleteInterfaceRemovesTheVLANPairsFirst(t *testing.T) {
	refusal := errors.New("VPP refuses the delete")
	for _, tc := range []struct {
		title   string
		refusal error
		want    []string
	}{
		{title: "deleted", want: []string{"delete eth0.100", "delete eth0"}},
		{title: "refused", refusal: refusal, want: []string{"delete eth0.100", "delete eth0", "add eth0", "add eth0.100"}},
	} {
		t.Run(tc.title, func(t *testing.T) {
			vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
			prepare(t, b)
			ensure(t, b, "eth0")
			ensure(t, b, "eth0.100")
			vpp.requests = nil
			vpp.sendErr = tc.refusal

			if err := b.DeleteInterface("eth0"); !errors.Is(err, tc.refusal) {
				t.Fatalf("DeleteInterface = %v, want %v", err, tc.refusal)
			}
			var asked []string
			for _, msg := range vpp.requests {
				req, isPair := msg.(*lcp.LcpItfPairAddDel)
				if !isPair {
					continue
				}
				if req.IsAdd {
					asked = append(asked, "add "+req.HostIfName)
				} else {
					asked = append(asked, "delete "+req.HostIfName)
				}
			}
			if !slices.Equal(asked, tc.want) {
				t.Errorf("pair requests = %v, want %v", asked, tc.want)
			}
		})
	}
}

// TestLatePairAsksForSync covers a pair made on an interface that had an address.
//
// VALIDATES: AC-11 -- Ze asks VPP once in an apply to copy the addresses, and only
// when there was one and `vpp lcp sync` is on.
// PREVENTS: a TAP without the address its interface has, on which BGP cannot bind.
// MUTATION: red when recordNew does not record the interface as uncopied.
func TestLatePairAsksForSync(t *testing.T) {
	for _, tc := range []struct {
		title     string
		sync      bool
		addressed []interface_types.InterfaceIndex
		want      int
	}{
		{"two interfaces with an address", true, []interface_types.InterfaceIndex{pairPort, pairDummy}, 1},
		{"no address", true, nil, 0},
		{"sync off", false, []interface_types.InterfaceIndex{pairPort}, 0},
	} {
		t.Run(tc.title, func(t *testing.T) {
			vpp, b := newPairVPP(t, vppcomp.LCPSettings{Sync: tc.sync})
			for _, index := range tc.addressed {
				vpp.addressed[index] = true
			}
			prepare(t, b)
			ensure(t, b, "eth0")
			ensure(t, b, "dum0")
			if err := b.FinishHostSides(); err != nil {
				t.Fatalf("FinishHostSides: %v", err)
			}
			if vpp.synced != tc.want {
				t.Errorf("VPP was asked %d times to copy addresses, want %d", vpp.synced, tc.want)
			}
			prepare(t, b)
			ensure(t, b, "eth0")
			if err := b.FinishHostSides(); err != nil {
				t.Fatalf("second FinishHostSides: %v", err)
			}
			if vpp.synced != tc.want {
				t.Errorf("an apply that made no pair asked VPP to copy addresses")
			}
		})
	}
}

// TestFailedSettingRemovesThePairOfAPort covers a kernel setting Ze cannot write.
//
// VALIDATES: a port loses its pair, and a dummy keeps its own. Both have the
// reason for ze doctor.
// PREVENTS: a port that learns a default route from a router advertisement.
// MUTATION: red when FailHostSide deletes the pair of a dummy, or keeps that of a
// port.
func TestFailedSettingRemovesThePairOfAPort(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	prepare(t, b)
	cause := errors.New("read-only file system")
	for _, name := range []string{"eth0", "dum0"} {
		ensure(t, b, name)
		if err := b.FailHostSide(name, cause); err != nil {
			t.Fatalf("FailHostSide(%s): %v", name, err)
		}
		if reason := faultOf(b, name); reason != cause.Error() {
			t.Errorf("%s: reason = %q, want %q", name, reason, cause)
		}
	}
	held := slices.Sorted(maps.Keys(vpp.pairs))
	if want := []interface_types.InterfaceIndex{pairDummy}; !slices.Equal(held, want) {
		t.Errorf("VPP holds the pairs of %v, want %v", held, want)
	}
}

// TestKeepHostSideReasonsForgetsARemovedInterface covers an interface that left the
// configuration.
//
// VALIDATES: its reason goes, and that of an interface that stays is kept.
// PREVENTS: a finding for an interface that no longer exists.
// MUTATION: red when keepFaults deletes nothing.
func TestKeepHostSideReasonsForgetsARemovedInterface(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	vpp.devices["eth0"], vpp.devices["tun0"] = 7, 8
	prepare(t, b)
	ensure(t, b, "eth0")
	ensure(t, b, "tun0")
	b.KeepHostSideReasons(map[string]bool{"eth0": true})
	if faultOf(b, "tun0") != "" {
		t.Error("the reason of a removed interface stays")
	}
	if faultOf(b, "eth0") == "" {
		t.Error("the reason of an interface that stays is gone")
	}
}

// TestMadeSaysWhatAnUndoRemoves covers the two pairs whose origin the answer of VPP
// does not give.
//
// VALIDATES: AC-19 -- Made is true for a request without an answer, whose pair a
// removal then asks VPP to delete, and for the pair VPP made by itself with a VLAN.
// PREVENTS: a failed commit that leaves a TAP behind.
// MUTATION: red when makePair records nothing for a missing answer, and when
// lookBeforePair calls keepPair in place of keepFoundPair.
func TestMadeSaysWhatAnUndoRemoves(t *testing.T) {
	t.Run("no answer", func(t *testing.T) {
		vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
		prepare(t, b)
		vpp.addError = iface.ErrBackendTimeout
		result, err := b.EnsureHostSide(pairRequest("eth0"))
		if !errors.Is(err, iface.ErrBackendTimeout) {
			t.Fatalf("error = %v, want the timeout", err)
		}
		if !result.Made {
			t.Error("Made = false, and VPP can have made the pair")
		}
		if _, err := b.RemoveHostSide("eth0"); err != nil {
			t.Fatalf("RemoveHostSide: %v", err)
		}
		if asked := vpp.deletes(); len(asked) != 1 {
			t.Errorf("VPP got %d deletes, want 1", len(asked))
		}
	})
	t.Run("made with the VLAN", func(t *testing.T) {
		vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
		prepare(t, b)
		ensure(t, b, "eth0")
		if err := vpp.add(&lcp.LcpItfPairAddDel{IsAdd: true, SwIfIndex: pairVLAN, HostIfName: "eth0.100"}); err != nil {
			t.Fatalf("VPP did not make the pair of the VLAN: %v", err)
		}
		if got, want := ensure(t, b, "eth0.100"), (iface.HostSideResult{Place: iface.HostSideOwnNamespace, Made: true, HostName: "eth0.100"}); got != want {
			t.Errorf("result = %+v, want %+v", got, want)
		}
	})
}

// TestVLANTakesTheNameOfItsParentsDevice covers a VLAN on a port whose pair
// somebody else made.
//
// VALIDATES: AC-8 -- its Linux device has the name of the parent's actual device.
// PREVENTS: a pair asked for under a name VPP does not use, refused as another one.
// MUTATION: red when EnsureHostSide does not call vlanHostName.
func TestVLANTakesTheNameOfItsParentsDevice(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	vpp.pairs[pairPort] = lcp.LcpItfPairDetails{PhySwIfIndex: pairPort, VifIndex: 42, HostIfName: "ppp-wan"}
	vpp.devices["ppp-wan"] = 42
	prepare(t, b)
	ensure(t, b, "eth0")
	if got := ensure(t, b, "eth0.100").HostName; got != "ppp-wan.100" {
		t.Errorf("Linux device of the VLAN = %q, want ppp-wan.100", got)
	}
}

// TestWriteHostSideSettingEntersTheNamespaceOfThePair covers the write of a setting
// that the sysctl component cannot reach.
//
// VALIDATES: AC-18 -- the write goes to the namespace the pair is in, and a leaf
// that is no setting name is refused.
// PREVENTS: the setting written where Ze runs, and a path outside net.ipv6.conf.
// MUTATION: red when WriteHostSideSetting passes no namespace.
func TestWriteHostSideSettingEntersTheNamespaceOfThePair(t *testing.T) {
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{Netns: "dataplane"})
	netnsFixture(t, "", "dataplane")
	prepare(t, b)
	if got := ensure(t, b, "eth0"); got.Place != iface.HostSideNamedNamespace {
		t.Fatalf("result = %+v, want a Linux side in a named namespace", got)
	}
	if err := b.WriteHostSideSetting("eth0", "accept_ra", "0"); err != nil {
		t.Fatalf("WriteHostSideSetting: %v", err)
	}
	if want := []string{"dataplane eth0 accept_ra 0"}; !slices.Equal(vpp.written, want) {
		t.Errorf("written = %v, want %v", vpp.written, want)
	}
	if err := b.WriteHostSideSetting("eth0", "../all/accept_ra", "0"); err == nil {
		t.Error("a path was taken for the name of a setting")
	}
}

// TestFixMissingNetnsOnlyUnderExec verifies that fixMissingNetns suggests
// `ip netns add <name>` only when VPP is active under exec; under systemd
// (where a unit drop-in may place VPP in another namespace) or when inactive,
// it returns empty.
//
// VALIDATES: D-1, R-9 -- fixMissingNetns() returns a command only for active exec.
// PREVENTS: suggesting `ip netns add` when VPP runs under systemd or is inactive.
// MUTATION: red when fixMissingNetns returns a command for StartMethodSystemd or inactive.
func TestFixMissingNetnsOnlyUnderExec(t *testing.T) {
	origMethod := getActiveVPPStartMethod
	t.Cleanup(func() {
		getActiveVPPStartMethod = origMethod
	})

	for _, tc := range []struct {
		name   string
		method vppcomp.StartMethod
		active bool
		want   string
	}{
		{name: "active exec", method: vppcomp.StartMethodExec, active: true, want: "ip netns add core"},
		{name: "active systemd", method: vppcomp.StartMethodSystemd, active: true, want: ""},
		{name: "active none", method: vppcomp.StartMethodNone, active: true, want: ""},
		{name: "inactive exec", method: vppcomp.StartMethodExec, active: false, want: ""},
		{name: "inactive systemd", method: vppcomp.StartMethodSystemd, active: false, want: ""},
		{name: "inactive none", method: vppcomp.StartMethodNone, active: false, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return tc.method, tc.active }
			if got := fixMissingNetns("core"); got != tc.want {
				t.Errorf("fixMissingNetns(\"core\") = %q, want %q (method=%q active=%t)", got, tc.want, tc.method, tc.active)
			}
		})
	}
}

// TestProcessPlaceChecksPeerNetnsUnderSystemd verifies that processPlace
// returns placeOwn directly under exec without probing the peer namespace,
// while under systemd (or when inactive) it calls vppPeerNetns so a unit
// drop-in placing VPP in another namespace is detected.
//
// VALIDATES: D-1, R-9 -- exec implies placeOwn; systemd inspects vppPeerNetns.
// PREVENTS: assuming VPP shares Ze's network namespace when a systemd drop-in moves it.
// MUTATION: red when processPlace skips vppPeerNetns under StartMethodSystemd or calls it under StartMethodExec.
func TestProcessPlaceChecksPeerNetnsUnderSystemd(t *testing.T) {
	origMethod, origPeer := getActiveVPPStartMethod, vppPeerNetns
	t.Cleanup(func() {
		getActiveVPPStartMethod, vppPeerNetns = origMethod, origPeer
	})

	t.Run("exec skips peer probe and returns placeOwn", func(t *testing.T) {
		getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodExec, true }
		called := false
		vppPeerNetns = func() (vppcomp.PeerNetworkNamespace, error) {
			called = true
			return vppcomp.PeerNetworkNamespaceOther, nil
		}
		got := processPlace()
		if called {
			t.Error("vppPeerNetns was called under StartMethodExec")
		}
		if got.kind != placeOwn {
			t.Errorf("processPlace().kind = %v, want placeOwn", got.kind)
		}
	})

	for _, tc := range []struct {
		name     string
		method   vppcomp.StartMethod
		active   bool
		relation vppcomp.PeerNetworkNamespace
		err      error
		wantKind pairPlaceKind
	}{
		{
			name:     "systemd same namespace",
			method:   vppcomp.StartMethodSystemd,
			active:   true,
			relation: vppcomp.PeerNetworkNamespaceSame,
			wantKind: placeOwn,
		},
		{
			name:     "systemd other namespace",
			method:   vppcomp.StartMethodSystemd,
			active:   true,
			relation: vppcomp.PeerNetworkNamespaceOther,
			wantKind: placeElsewhere,
		},
		{
			name:     "systemd unknown namespace",
			method:   vppcomp.StartMethodSystemd,
			active:   true,
			relation: vppcomp.PeerNetworkNamespaceUnknown,
			err:      errors.New("permission denied"),
			wantKind: placeUnknown,
		},
		{
			name:     "inactive falls back to peer probe",
			method:   vppcomp.StartMethodExec,
			active:   false,
			relation: vppcomp.PeerNetworkNamespaceOther,
			wantKind: placeElsewhere,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return tc.method, tc.active }
			called := false
			vppPeerNetns = func() (vppcomp.PeerNetworkNamespace, error) {
				called = true
				return tc.relation, tc.err
			}
			got := processPlace()
			if !called {
				t.Error("vppPeerNetns was not called")
			}
			if got.kind != tc.wantKind {
				t.Errorf("processPlace().kind = %v, want %v", got.kind, tc.wantKind)
			}
		})
	}
}

// VALIDATES: D-8, Finding 12 -- hostSideState.ownLinuxDevice refuses a pair in
// any namespace other than Ze's own (or unknown/elsewhere VPP process namespace)
// while accepting namedPlace when compareNetns proves it is Ze's own namespace.
func TestControlDeviceRefusesOtherNamespace(t *testing.T) {
	for _, tc := range []struct {
		name    string
		settled pairPlace
		pair    hostPair
		wantErr bool
	}{
		{
			name:    "placeNamed refuses",
			settled: pairPlace{kind: placeNamed, netns: "dataplane"},
			pair:    hostPair{hostName: "tap0", linuxIndex: 21, netns: "dataplane"},
			wantErr: true,
		},
		{
			name:    "placeUnopened refuses",
			settled: pairPlace{kind: placeUnopened, netns: "dataplane"},
			pair:    hostPair{hostName: "tap0", linuxIndex: 21, netns: "dataplane"},
			wantErr: true,
		},
		{
			name:    "placeElsewhere refuses",
			settled: pairPlace{kind: placeElsewhere},
			pair:    hostPair{hostName: "tap0", linuxIndex: 21},
			wantErr: true,
		},
		{
			name:    "placeUnknown refuses",
			settled: pairPlace{kind: placeUnknown},
			pair:    hostPair{hostName: "tap0", linuxIndex: 21},
			wantErr: true,
		},
		{
			name:    "pair netns mismatch refuses even under placeOwn",
			settled: pairPlace{kind: placeOwn, netns: ""},
			pair:    hostPair{hostName: "tap0", linuxIndex: 21, netns: "other"},
			wantErr: true,
		},
		{
			name:    "placeOwn matching netns succeeds",
			settled: pairPlace{kind: placeOwn, netns: "ze-ns"},
			pair:    hostPair{hostName: "tap0", linuxIndex: 21, netns: "ze-ns"},
			wantErr: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := hostSideState{
				settled: tc.settled,
				pairs: map[interface_types.InterfaceIndex]hostPair{
					pairPort: tc.pair,
				},
			}
			dev, err := state.ownLinuxDevice(pairPort, "eth0")
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ownLinuxDevice succeeded (%+v), want error", dev)
				}
				return
			}
			if err != nil {
				t.Fatalf("ownLinuxDevice failed: %v", err)
			}
			if dev.Name != "tap0" || dev.Index != 21 {
				t.Fatalf("ownLinuxDevice = %+v, want {Name:tap0 Index:21}", dev)
			}
		})
	}
}
