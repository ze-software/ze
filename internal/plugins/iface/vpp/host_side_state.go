// Design: docs/research/vpp-deployment-reference.md -- the LCP pairs VPP holds, as Ze records them
// Overview: host_side.go -- the methods that change these records
// Related: doctor_lcp_pair.go -- the finding for each fault

package ifacevpp

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/lcp"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pairOwner says who made a pair.
type pairOwner uint8

const (
	// ownerUndecided is a pair VPP held when Ze connected, for an interface no
	// apply asked about yet.
	ownerUndecided pairOwner = iota
	ownerZe
	// ownerForeign is a pair somebody else made on a port. Ze never deletes it.
	ownerForeign
)

// pairRecords says whether the records are those of the pairs VPP holds. The zero
// value is a backend that connected to no VPP yet, so it can miss no pair.
type pairRecords uint8

const (
	// recordsOwed is a new connection, whose pairs Ze has not read.
	recordsOwed pairRecords = iota + 1
	recordsRead
)

// hostPair is one LCP pair VPP holds.
type hostPair struct {
	hostName string
	// linuxIndex is the index VPP reports for the Linux device, and 0 when Ze has
	// not read it.
	linuxIndex int
	netns      string
	hostType   lcp.LcpItfHostType
	owner      pairOwner
	// kind and configured are those of the last request for the interface.
	kind       iface.HostSideKind
	configured string
}

// hostSideFault is why an interface has no Linux side, or has one that Ze cannot
// use as it should.
type hostSideFault struct {
	configured string
	hostName   string
	cause      error
	// fix is the command that clears the fault. It is empty when no one command does.
	fix string
	// kept is true when the interface has its Linux side all the same.
	kept bool
	// vlans are the VLANs that have no Linux side because this interface has none.
	vlans []string
}

// hostSideState is what the backend records about Linux sides. Its methods are
// safe for concurrent use: ze doctor reads it beside an apply.
type hostSideState struct {
	mu sync.Mutex
	// place is where a new pair goes. It is undecided until somebody asks.
	place pairPlace
	// settled is the last place an apply settled. begin keeps it, for a reader
	// beside an apply.
	settled pairPlace
	// noPlugin is the answer that this VPP has no request for a pair, or nil.
	noPlugin error
	records  pairRecords
	pairs    map[interface_types.InterfaceIndex]hostPair
	// uncopied holds the interfaces that got a pair since VPP last copied the
	// addresses of every interface to its Linux device.
	uncopied map[interface_types.InterfaceIndex]struct{}
	// faults has the name of the interface as its key, as a request gives it.
	faults map[string]*hostSideFault
}

// begin opens again what one apply settles: the place, and whether VPP can make
// a pair.
func (s *hostSideState) begin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.place, s.noPlugin = pairPlace{}, nil
}

func (s *hostSideState) currentPlace() pairPlace {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.place
}

func (s *hostSideState) setPlace(place pairPlace) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.place, s.settled = place, place
}

// fixVPPLCPControl names the configuration change and diagnostic command that
// repair a missing Linux Control Plane (LCP) device on a VPP interface.
const fixVPPLCPControl = "set vpp lcp enabled true; ze show doctor"

// noLinuxDeviceError builds a structured operator error explaining why label
// has no usable Linux LCP control-plane device in Ze's network namespace.
func noLinuxDeviceError(label, why string) error {
	var problem textbuf.Buffer
	problem.Str("interface ").Quoted(label).Str(" has no Linux control device on VPP")
	return opererr.Wrap(errNoLinuxDevice, problem.String(), why, fixVPPLCPControl)
}

// ownLinuxDevice answers the Linux control-plane device (name and kernel
// ifindex) of the interface at index when VPP holds a verified LCP pair in
// Ze's own network namespace. Otherwise it returns a structured *opererr.Error
// naming label, the reason no Linux device is available, and the fix.
func (s *hostSideState) ownLinuxDevice(index interface_types.InterfaceIndex, label string) (iface.LinuxControlDevice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pair, held := s.pairs[index]
	if !held {
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"VPP has no Linux Control Plane (LCP) pair for this interface in Ze's network namespace")
	}
	switch s.settled.kind {
	case placeOwn:
	case placeUndecided:
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"VPP LCP placement is not active in Ze's network namespace (LCP may be disabled or pairs were not yet read)")
	case placeNamed:
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"VPP places LCP devices in a different network namespace than Ze")
	case placeUnopened:
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"Ze cannot open the network namespace where VPP places LCP devices")
	case placeElsewhere:
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"VPP runs in a different network namespace than Ze")
	case placeUnknown:
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"Ze could not confirm that VPP runs in Ze's network namespace")
	default:
		panic("BUG: ifacevpp: unknown pairPlaceKind")
	}
	if pair.netns != s.settled.netns {
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"the interface's LCP pair lives in a different network namespace than Ze")
	}
	if pair.hostName == "" {
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"VPP reported no Linux device name for the interface's LCP pair")
	}
	if pair.linuxIndex <= 0 {
		return iface.LinuxControlDevice{}, noLinuxDeviceError(label,
			"VPP has not reported a valid Linux interface index for the interface's LCP pair")
	}
	return iface.LinuxControlDevice{Name: pair.hostName, Index: pair.linuxIndex}, nil
}

func (s *hostSideState) pluginAbsent() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.noPlugin != nil
}

// setNoPlugin records VPP's answer that it has no request for a pair.
func (s *hostSideState) setNoPlugin(answer error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noPlugin = answer
}

// setUnread says that a VPP was connected whose pairs Ze has not read.
func (s *hostSideState) setUnread() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records, s.settled = recordsOwed, pairPlace{}
}

func (s *hostSideState) isUnread() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.records == recordsOwed
}

// replace makes the records those of the pairs VPP reports. A pair that is still
// the one recorded keeps its owner and its request.
func (s *hostSideState) replace(reported []lcp.LcpItfPairDetails) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held := make(map[interface_types.InterfaceIndex]hostPair, len(reported))
	for i := range reported {
		pair := pairFromDetails(&reported[i])
		index := reported[i].PhySwIfIndex
		if known, recorded := s.pairs[index]; recorded && known.hostName == pair.hostName {
			pair.owner, pair.kind, pair.configured = known.owner, known.kind, known.configured
		}
		held[index] = pair
	}
	s.pairs, s.records = held, recordsRead
}

func pairFromDetails(details *lcp.LcpItfPairDetails) hostPair {
	return hostPair{
		hostName:   trimCString(details.HostIfName),
		linuxIndex: int(details.VifIndex),
		netns:      trimCString(details.Netns),
		hostType:   details.HostIfType,
	}
}

func (s *hostSideState) pair(index interface_types.InterfaceIndex) (hostPair, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pair, held := s.pairs[index]
	return pair, held
}

func (s *hostSideState) record(index interface_types.InterfaceIndex, pair *hostPair) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pairs == nil {
		s.pairs = make(map[interface_types.InterfaceIndex]hostPair)
	}
	s.pairs[index] = *pair
}

// recordNew records a pair VPP has just made, which holds none of the addresses
// its interface had before.
func (s *hostSideState) recordNew(index interface_types.InterfaceIndex, pair *hostPair) {
	s.record(index, pair)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uncopied == nil {
		s.uncopied = make(map[interface_types.InterfaceIndex]struct{})
	}
	s.uncopied[index] = struct{}{}
}

// forget drops the record of a pair that VPP no longer holds.
func (s *hostSideState) forget(index interface_types.InterfaceIndex) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pairs, index)
	delete(s.uncopied, index)
}

// holder answers the interface, other than the one at index, whose Linux device
// has hostName in the namespace called netns.
func (s *hostSideState) holder(hostName, netns string, index interface_types.InterfaceIndex) (interface_types.InterfaceIndex, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for other := range s.pairs {
		if other == index {
			continue
		}
		if s.pairs[other].hostName == hostName && s.pairs[other].netns == netns {
			return other, true
		}
	}
	return 0, false
}

func (s *hostSideState) uncopiedIndexes() []interface_types.InterfaceIndex {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.uncopied))
}

func (s *hostSideState) setCopied() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uncopied = nil
}

func (s *hostSideState) setFault(name string, fault *hostSideFault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.faults == nil {
		s.faults = make(map[string]*hostSideFault)
	}
	own := *fault
	s.faults[name] = &own
}

// addVLAN names a VLAN in the fault of its parent. A parent without a fault has
// no Linux side for a reason that another finding gives.
func (s *hostSideState) addVLAN(parent, configured string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fault, known := s.faults[parent]
	if !known {
		return
	}
	if slices.Contains(fault.vlans, configured) {
		return
	}
	// A reader can hold the fault, so the longer list goes in a new one.
	longer := *fault
	longer.vlans = append(slices.Clone(fault.vlans), configured)
	s.faults[parent] = &longer
}

func (s *hostSideState) clearFault(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.faults, name)
}

// keepFaults forgets the faults of every interface that is not in kept.
func (s *hostSideState) keepFaults(kept map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.faults, func(name string, _ *hostSideFault) bool { return !kept[name] })
}

// sortedFaults answers the faults in the order of the configured names. Nothing
// changes a fault after it is recorded.
func (s *hostSideState) sortedFaults() []*hostSideFault {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.SortedFunc(maps.Values(s.faults), func(a, b *hostSideFault) int {
		return strings.Compare(a.configured, b.configured)
	})
}
