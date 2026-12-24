// Design: docs/architecture/iface/management.md -- the Linux side of a data-plane interface
// Related: host_side_apply.go -- the steps of an apply that ask for a Linux side and remove one
// Related: lcp_pair.go -- reads one pair back, for a caller that opens its device
// Related: backend.go -- optional capabilities of the selected interface backend

package iface

// HostSideKind says what an interface is to the backend that gives it a Linux
// side, because the backend answers a pair it cannot make differently for each.
type HostSideKind uint8

const (
	// HostSideUnspecified is the zero value. No request carries it.
	HostSideUnspecified HostSideKind = iota
	// HostSidePort is an Ethernet port, which the backend did not make.
	HostSidePort
	// HostSideVLAN is a VLAN on any other interface.
	HostSideVLAN
	// HostSideTunnel is a tunnel, VXLAN and WireGuard included.
	HostSideTunnel
	// HostSideOwned is a dummy or a bond. A pair the backend refuses for one
	// fails the apply.
	HostSideOwned
)

// HostSideList is one interface list of the configuration whose entries get a
// Linux side.
type HostSideList struct {
	// Name is the YANG list name.
	Name string
	Kind HostSideKind
}

// HostSideLists answers those of every registered interface kind, in the order of
// an apply, for a check that judges a configuration before Ze runs it.
func HostSideLists() []HostSideList {
	var lists []HostSideList
	for i := range registeredKinds {
		if registeredKinds[i].HostSide != HostSideUnspecified {
			lists = append(lists, HostSideList{Name: registeredKinds[i].Name, Kind: registeredKinds[i].HostSide})
		}
	}
	return lists
}

// HostSideRequest asks for the Linux side of one interface.
type HostSideRequest struct {
	// Interface is the backend's name of the interface, as AddAddress takes it.
	Interface string
	// Configured is the name in the configuration, for messages.
	Configured string
	// HostName is the wanted name of the Linux device.
	HostName string
	Kind     HostSideKind
	// Parent is the Interface of the parent. It is empty for every kind but
	// HostSideVLAN.
	Parent string
}

// HostSidePlace says where the Linux side of an interface is.
type HostSidePlace uint8

const (
	// HostSideNone is an interface with no Linux side. The backend has recorded
	// why, where ze doctor has something to say about it.
	HostSideNone HostSidePlace = iota
	// HostSideOwnNamespace is a Linux side in the network namespace Ze runs in.
	HostSideOwnNamespace
	// HostSideNamedNamespace is a Linux side in another namespace, which Ze can
	// open.
	HostSideNamedNamespace
	// HostSideOutOfReach is a Linux side that Ze cannot reach, or of which it
	// cannot tell where it is.
	HostSideOutOfReach
)

// HostSideResult is the Linux side an interface has after EnsureHostSide.
type HostSideResult struct {
	Place HostSidePlace
	// Made is false when the pair was there before, and an undo then keeps it.
	// It is true when this call made the pair, when the data plane made it by
	// itself with a VLAN since the last PrepareHostSides, and, with an error,
	// when the data plane did not answer and can have made it.
	Made bool
	// HostName is the actual name of the Linux device. A pair somebody else
	// made on a port keeps its own.
	HostName string
	// Foreign is a pair somebody else made on a port. Ze uses it, never deletes
	// it, and writes no setting of its device.
	Foreign bool
}

// HostSideBackend is an optional capability of an interface backend whose
// interfaces live outside Linux, and which can give each a Linux device of its
// own. A backend whose interfaces are Linux devices does not implement it.
//
// The methods are NOT safe for concurrent use: the caller MUST hold the apply
// lock, or run in the undo of an operation, which no apply runs beside.
type HostSideBackend interface {
	// PrepareHostSides settles in which namespace a Linux side would go, and
	// reads the pairs the data plane holds. The caller MUST call it before any
	// other method and before it makes a VLAN, in each apply. It changes
	// nothing, so an undo can call it again.
	PrepareHostSides() error

	// RefuseVLANHostName answers an error when making a VLAN on parent would let
	// the data plane take a Linux device that already has the name of the VLAN.
	// hostName is that name in the configuration. The backend judges the one of
	// the actual device of parent. The caller MUST call it before it makes the
	// VLAN.
	RefuseVLANHostName(parent, hostName string) error

	// EnsureHostSide makes the Linux side, or keeps the one there is.
	//
	// HostSideNone with no error is an interface that gets none and forwards
	// without it. The backend has then recorded the reason for ze doctor, except
	// where the configuration asks for no Linux side. That is the answer for a
	// VLAN whose parent has none, and the reason of the parent then names it.
	//
	// An error means that the data plane did not answer, or refused the pair of a
	// HostSideOwned.
	EnsureHostSide(HostSideRequest) (HostSideResult, error)

	// WriteHostSideSetting writes net.ipv6.conf.<device>.<leaf> for the Linux
	// side of iface, in the namespace that device is in, and reads it back.
	WriteHostSideSetting(iface, leaf, value string) error

	// FailHostSide says that a kernel setting of the Linux side of iface could
	// not be written. The backend removes the pair of a port, a VLAN or a tunnel,
	// and keeps that of a HostSideOwned. It records cause for ze doctor in both.
	// The caller MUST first remove the pairs of the VLANs over iface.
	FailHostSide(iface string, cause error) error

	// RemoveHostSide removes the pair Ze made for iface. removed is false when
	// there was none, and then the data plane was asked nothing. A pair somebody
	// else made stays.
	RemoveHostSide(iface string) (removed bool, err error)

	// FinishHostSides ends the pairs of one apply. The caller MUST call it after
	// the last EnsureHostSide and before it adds an address. Linux holds the
	// addresses of every paired interface when it returns nil. The undo of an
	// apply that made a pair again calls it once more.
	FinishHostSides() error

	// KeepHostSideReasons forgets the reasons recorded for ze doctor, except
	// those of interfaces. The data plane is asked nothing.
	KeepHostSideReasons(interfaces map[string]bool)
}
