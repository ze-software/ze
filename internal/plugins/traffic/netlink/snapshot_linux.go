// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- traffic control original-qdisc restore
// Related: ops_linux.go -- traffic control operation seam used by snapshot checks
// Related: ai/rules/architecture.md -- the original-qdisc snapshot persists in
// the managed store (database/) via internal/core/statestore, not a loose
// file, so appliance state lives inside the managed, backed-up store.

//go:build linux

package trafficnetlink

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

var errLinuxBootIdIsEmpty = errors.New("linux boot id is empty")

const tcSnapshotVersion = 1

type tcSnapshotStore struct {
	Version    int                            `json:"version"`
	Interfaces map[string]tcInterfaceSnapshot `json:"interfaces"`
}

type tcInterfaceSnapshot struct {
	Interface    string          `json:"interface"`
	IfIndex      int             `json:"if-index"`
	HardwareAddr string          `json:"hardware-address"`
	BootID       string          `json:"boot-id"`
	Qdisc        tcQdiscSnapshot `json:"qdisc"`
	// Policer says that Ze installed its ingress policer on the device, or was about to
	// (ensureSnapshot). While it is false, a filter in the place of that policer is
	// somebody else's.
	Policer bool `json:"policer,omitempty"`
	// EgressPolicer says that Ze installed its egress clsact policer on the device
	// (for subscriber mode policer), or was about to.
	EgressPolicer bool `json:"egress-policer,omitempty"`
}

func (s tcInterfaceSnapshot) hasRootSnapshot() bool {
	return s.Qdisc.Type != ""
}

type tcQdiscSnapshot struct {
	Type  string          `json:"type"`
	Attrs tcQdiscAttrs    `json:"attrs"`
	Data  json.RawMessage `json:"data"`
}

type tcQdiscAttrs struct {
	Handle       uint32  `json:"handle"`
	Parent       uint32  `json:"parent"`
	IngressBlock *uint32 `json:"ingress-block,omitempty"`
}

func currentBootID() (string, error) {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", fmt.Errorf("read linux boot id: %w", err)
	}
	id := strings.TrimSpace(string(b))
	if id == "" {
		return "", errLinuxBootIdIsEmpty
	}
	return id, nil
}

// loadTCSnapshots reads the persisted original-qdisc snapshots from the shared
// zefs store under KeyTrafficTCSnapshot. Best-effort: an unregistered store or a
// missing key yields an empty set (nothing to restore) with no error. A blob that
// is present but corrupt or of an unsupported version is rejected with an error, so
// the backend fails loudly rather than silently discarding restore state. The
// process-wide store is registered once at startup via statestore.SetStore; tests
// register a temp store.
func loadTCSnapshots() (map[string]tcInterfaceSnapshot, error) {
	data, ok := statestore.Get(zefs.KeyTrafficTCSnapshot.Pattern)
	if !ok {
		return map[string]tcInterfaceSnapshot{}, nil
	}
	var store tcSnapshotStore
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, fmt.Errorf("parse traffic control snapshot store: %w", err)
	}
	if store.Version != tcSnapshotVersion {
		return nil, fmt.Errorf("traffic control snapshot store: unsupported version %d", store.Version)
	}
	if store.Interfaces == nil {
		store.Interfaces = map[string]tcInterfaceSnapshot{}
	}
	return store.Interfaces, nil
}

// saveTCSnapshots persists the versioned snapshot store into the shared zefs store
// under KeyTrafficTCSnapshot. When no snapshots remain the key is removed so a stale
// blob does not linger. Persistence is best-effort: statestore no-ops when no store
// is registered, so a missing store never fails Apply/Close. Callers that must NOT
// destroy state without a durable snapshot (the qdisc-replace path) gate on
// statestore.Store() != nil BEFORE the destructive operation rather than relying on
// this best-effort save.
func saveTCSnapshots(snapshots map[string]tcInterfaceSnapshot) error {
	if len(snapshots) == 0 {
		return statestore.Remove(zefs.KeyTrafficTCSnapshot.Pattern)
	}
	store := tcSnapshotStore{Version: tcSnapshotVersion, Interfaces: snapshots}
	data, err := json.Marshal(store)
	if err != nil {
		return fmt.Errorf("marshal traffic control snapshot store: %w", err)
	}
	if _, err := statestore.Put(zefs.KeyTrafficTCSnapshot.Pattern, data); err != nil {
		return fmt.Errorf("persist traffic control snapshot store: %w", err)
	}
	return nil
}

func newInterfaceSnapshot(link netlink.Link, bootID string, qdisc netlink.Qdisc) (tcInterfaceSnapshot, error) {
	qs, err := newQdiscSnapshot(qdisc)
	if err != nil {
		return tcInterfaceSnapshot{}, err
	}
	attrs := link.Attrs()
	return tcInterfaceSnapshot{
		Interface:    attrs.Name,
		IfIndex:      attrs.Index,
		HardwareAddr: attrs.HardwareAddr.String(),
		BootID:       bootID,
		Qdisc:        qs,
	}, nil
}

// linkIdentity answers whether a live link is the device a snapshot was taken of.
type linkIdentity uint8

const (
	linkIdentityUnspecified linkIdentity = iota
	// linkSame is that device.
	linkSame
	// linkOther is another device under its name, or any device after a reboot. It
	// holds no qdisc that Ze installed under that snapshot. It can hold one that Ze
	// installed under another name, when it was renamed (followRenames).
	linkOther
	// linkAddressChanged differs in the hardware address alone. That is the same
	// device after an address change, or one of another network namespace that
	// has the same index.
	linkAddressChanged
)

// compareLink compares the snapshot with a live link of the same name. Within one
// boot and one network namespace the kernel gives a new device a new index.
func (s tcInterfaceSnapshot) compareLink(link netlink.Link, bootID string) linkIdentity {
	attrs := link.Attrs()
	if s.BootID != bootID {
		return linkOther
	}
	if s.Interface != attrs.Name {
		return linkOther
	}
	if s.IfIndex != attrs.Index {
		return linkOther
	}
	stored, err := hex.DecodeString(strings.ReplaceAll(s.HardwareAddr, ":", ""))
	if err != nil {
		return linkAddressChanged
	}
	if !bytes.Equal(stored, attrs.HardwareAddr) {
		return linkAddressChanged
	}
	return linkSame
}

// qdiscTypeNoqueue is the kernel's name for "this interface has no queueing
// discipline configured". It is the default root on every virtual interface --
// veth, dummy, bridge, and anything else the kernel gives no real queue -- so it
// is the state a QoS config is most often applied FROM, not an exotic corner.
const qdiscTypeNoqueue = "noqueue"

// qdiscTypeNoop is the kernel's name for the root of an interface that has none
// yet: one that was not up since it was made, or since its root was deleted. The
// kernel does not list it, and makes its default when the interface comes up.
const qdiscTypeNoop = "noop"

// hiddenRoot stands for the noop root that the kernel does not list.
func hiddenRoot(linkIndex int) netlink.Qdisc {
	return &netlink.GenericQdisc{
		QdiscAttrs: netlink.QdiscAttrs{LinkIndex: linkIndex, Parent: netlink.HANDLE_ROOT},
		QdiscType:  qdiscTypeNoop,
	}
}

const (
	// qdiscTypeHTB is the kernel's name for the HTB root this package installs for
	// a class-based QoS config, and the name the integration tests read back out of
	// the kernel to confirm it landed.
	qdiscTypeHTB = "htb"

	// Kernel qdisc type names shared by snapshot restore, classless-qdisc checks,
	// and kernel capability enrolment.
	qdiscTypeFQCodel = "fq_codel"
	qdiscTypeSFQ     = "sfq"
	qdiscTypeTBF     = "tbf"
	qdiscTypeNetem   = "netem"
)

// newQdiscSnapshot records a root qdisc. A root the kernel made itself needs no
// parameters and can be of any kind (restoredByDelete). One that somebody
// installed is recorded with its parameters, or refused when Ze cannot make it
// again.
func newQdiscSnapshot(qdisc netlink.Qdisc) (tcQdiscSnapshot, error) {
	bare := tcQdiscSnapshot{Type: qdisc.Type(), Attrs: snapshotAttrs(qdisc.Attrs())}
	if bare.restoredByDelete() {
		return bare, nil
	}
	if generic, ok := qdisc.(*netlink.GenericQdisc); ok {
		// noqueue has no parameters. Any other GenericQdisc (mq, cake, ...) does
		// carry state, and this backend cannot reproduce it (ai/rules/protocol.md).
		if generic.Type() != qdiscTypeNoqueue {
			return tcQdiscSnapshot{}, fmt.Errorf("qdisc %q cannot be snapshotted exactly by backend kernel", qdisc.Type())
		}
		return bare, nil
	}
	switch qdisc.(type) {
	case *netlink.PfifoFast, *netlink.Prio, *netlink.Htb, *netlink.Hfsc,
		*netlink.Tbf, *netlink.Netem, *netlink.Fq, *netlink.FqCodel, *netlink.Sfq:
		b, err := json.Marshal(qdisc)
		if err != nil {
			return tcQdiscSnapshot{}, fmt.Errorf("snapshot qdisc %q: %w", qdisc.Type(), err)
		}
		return tcQdiscSnapshot{Type: qdisc.Type(), Attrs: snapshotAttrs(qdisc.Attrs()), Data: b}, nil
	default:
		return tcQdiscSnapshot{}, fmt.Errorf("qdisc %q cannot be restored exactly by backend kernel", qdisc.Type())
	}
}

func snapshotAttrs(attrs *netlink.QdiscAttrs) tcQdiscAttrs {
	var ingressBlock *uint32
	if attrs.IngressBlock != nil {
		v := *attrs.IngressBlock
		ingressBlock = &v
	}
	return tcQdiscAttrs{Handle: attrs.Handle, Parent: attrs.Parent, IngressBlock: ingressBlock}
}

func (a tcQdiscAttrs) toNetlink(linkIndex int) netlink.QdiscAttrs {
	return netlink.QdiscAttrs{LinkIndex: linkIndex, Handle: a.Handle, Parent: a.Parent, IngressBlock: a.IngressBlock}
}

// restoredByDelete reports whether returning the interface to this snapshot is
// done by DELETING the root qdisc rather than by replacing it.
//
// Handle 0 says so. The kernel gives it to the roots it makes itself, and a handle
// of its own to each root that a request installed (qdisc_alloc_handle,
// net/sched/sch_api.c). When a root is deleted, the kernel makes its default again:
// noqueue on a virtual interface, mq on a card with several queues, and
// net.core.default_qdisc on another. When that sysctl changed since the snapshot,
// the interface gets the new default.
//
// The snapshots of an earlier Ze hold the parameters of such a root too. They are
// not used.
func (s tcQdiscSnapshot) restoredByDelete() bool { return s.Attrs.Handle == 0 }

func (s tcQdiscSnapshot) toNetlink(linkIndex int) (netlink.Qdisc, error) {
	// Callers must route a delete-restored snapshot through qdiscDel; there is no
	// qdisc object to install for it. Guarded rather than assumed: a future caller
	// that forgets gets a named error, not a nil qdisc handed to the kernel.
	if s.restoredByDelete() {
		return nil, fmt.Errorf("qdisc %q is restored by deleting the root, not by replacing it", s.Type)
	}
	switch s.Type {
	case qdiscTypeNoqueue:
		return &netlink.GenericQdisc{QdiscAttrs: s.Attrs.toNetlink(linkIndex), QdiscType: qdiscTypeNoqueue}, nil
	case "pfifo_fast":
		var q netlink.PfifoFast
		return finishSnapshotQdisc(&q, s, linkIndex)
	case "prio":
		var q netlink.Prio
		return finishSnapshotQdisc(&q, s, linkIndex)
	case qdiscTypeHTB:
		var q netlink.Htb
		return finishSnapshotQdisc(&q, s, linkIndex)
	case "hfsc":
		var q netlink.Hfsc
		return finishSnapshotQdisc(&q, s, linkIndex)
	case qdiscTypeTBF:
		var q netlink.Tbf
		return finishSnapshotQdisc(&q, s, linkIndex)
	case qdiscTypeNetem:
		var q netlink.Netem
		return finishSnapshotQdisc(&q, s, linkIndex)
	case "fq":
		var q netlink.Fq
		return finishSnapshotQdisc(&q, s, linkIndex)
	case qdiscTypeFQCodel:
		var q netlink.FqCodel
		return finishSnapshotQdisc(&q, s, linkIndex)
	case qdiscTypeSFQ:
		var q netlink.Sfq
		return finishSnapshotQdisc(&q, s, linkIndex)
	default:
		return nil, fmt.Errorf("qdisc %q cannot be restored exactly by backend kernel", s.Type)
	}
}

func finishSnapshotQdisc[T netlink.Qdisc](q T, s tcQdiscSnapshot, linkIndex int) (netlink.Qdisc, error) {
	if err := json.Unmarshal(s.Data, q); err != nil {
		return nil, fmt.Errorf("restore qdisc %q snapshot: %w", s.Type, err)
	}
	*q.Attrs() = s.Attrs.toNetlink(linkIndex)
	return q, nil
}
