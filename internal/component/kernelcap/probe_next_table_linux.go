//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: probe.go -- the shared /proc root and the test override
// Related: probe_other.go -- the non-Linux counterpart returning StateUnknown
// Related: namespace_linux.go -- InThrowawayNetworkNamespace
//
// Behavioral probe for Linux next-table LWTUNNEL redirection
// (CONFIG_LWTUNNEL_NEXT_TABLE, deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch).
//
// Inside a throwaway network namespace, the probe brings loopback (lo) up and
// attempts a test RouteAdd on lo carrying LWTUNNEL_ENCAP_NEXT_TABLE (11) with
// LWT_NEXT_TABLE_ID = 254. The first definitive verdict (present or absent) is
// memoized for the process life because CONFIG_LWTUNNEL_NEXT_TABLE is compiled
// in; unknown and denied verdicts are never kept.

package kernelcap

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	lwtunnelEncapNextTable = 11
	lwtNextTableIDAttr     = 1
	nextTableProbeTargetID = 254
	nlattrHeaderSize       = 4
	nlattrU32Size          = 8
)

type nextTableProbeEncap struct {
	tableID uint32
}

// Type returns LWTUNNEL_ENCAP_NEXT_TABLE.
func (e *nextTableProbeEncap) Type() int {
	return lwtunnelEncapNextTable
}

// Encode serializes LWT_NEXT_TABLE_ID as a netlink u32 attribute.
func (e *nextTableProbeEncap) Encode() ([]byte, error) {
	if e == nil {
		return nil, errors.New("next-table encap is nil")
	}
	if e.tableID == 0 {
		return nil, errors.New("next-table encap requires a non-zero table ID")
	}
	buf := make([]byte, nlattrU32Size)
	binary.NativeEndian.PutUint16(buf[0:2], nlattrU32Size)
	binary.NativeEndian.PutUint16(buf[2:4], lwtNextTableIDAttr)
	binary.NativeEndian.PutUint32(buf[4:8], e.tableID)
	return buf, nil
}

// Decode parses LWT_NEXT_TABLE_ID from nested RTA_ENCAP bytes.
func (e *nextTableProbeEncap) Decode(buf []byte) error {
	for len(buf) >= nlattrHeaderSize {
		attrLen := int(binary.NativeEndian.Uint16(buf[0:2]))
		attrType := binary.NativeEndian.Uint16(buf[2:4])
		if attrLen < nlattrHeaderSize {
			return fmt.Errorf("next-table encap: attribute length %d below minimum %d", attrLen, nlattrHeaderSize)
		}
		if attrLen > len(buf) {
			return fmt.Errorf("next-table encap: attribute length %d exceeds buffer %d", attrLen, len(buf))
		}
		if attrType == lwtNextTableIDAttr {
			if attrLen != nlattrU32Size {
				return fmt.Errorf("next-table encap: invalid table ID attribute length %d", attrLen)
			}
			id := binary.NativeEndian.Uint32(buf[4:8])
			if id == 0 {
				return errors.New("next-table encap: table ID must be non-zero")
			}
			e.tableID = id
			return nil
		}
		aligned := (attrLen + 3) &^ 3
		if aligned > len(buf) {
			break
		}
		buf = buf[aligned:]
	}
	return errors.New("next-table encap: missing LWT_NEXT_TABLE_ID attribute")
}

// String formats the encap for diagnostics.
func (e *nextTableProbeEncap) String() string {
	if e == nil {
		return "next-table <nil>"
	}
	var tb textbuf.Buffer
	tb.Str("next-table ").Uint32(e.tableID)
	return tb.String()
}

// Equal reports whether x is a *nextTableProbeEncap with the same table ID.
func (e *nextTableProbeEncap) Equal(x netlink.Encap) bool {
	o, ok := x.(*nextTableProbeEncap)
	if !ok {
		return false
	}
	if e == o {
		return true
	}
	if e == nil {
		return false
	}
	if o == nil {
		return false
	}
	return e.tableID == o.tableID
}

var nextTableProbeMemo struct {
	mu     sync.Mutex
	cached bool
	result Result
}

// nextTableProbeRunner runs one uncached next-table probe. A var so unit tests
// drive memoization deterministically without namespaces.
var nextTableProbeRunner = runNextTableProbe

// NextTable reports whether the running kernel supports LWTUNNEL_ENCAP_NEXT_TABLE
// redirection routes (CONFIG_LWTUNNEL_NEXT_TABLE,
// deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch).
//
// Safe for concurrent use.
func NextTable() Result {
	nextTableProbeMemo.mu.Lock()
	defer nextTableProbeMemo.mu.Unlock()
	if nextTableProbeMemo.cached {
		return nextTableProbeMemo.result
	}
	res := nextTableProbeRunner()
	if isDefinitiveSingleState(res.State) {
		nextTableProbeMemo.cached = true
		nextTableProbeMemo.result = res
	}
	return res
}

// resetNextTableProbeMemo clears the memoized verdict for unit tests.
func resetNextTableProbeMemo() {
	nextTableProbeMemo.mu.Lock()
	nextTableProbeMemo.cached = false
	nextTableProbeMemo.result = Result{}
	nextTableProbeMemo.mu.Unlock()
}

func runNextTableProbe() Result {
	return InThrowawayNetworkNamespace(askNextTableInThrowawayNamespace)
}

func askNextTableInThrowawayNamespace() Result {
	handle, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		return Result{State: StateUnknown, Reason: fmt.Errorf("open rtnetlink in the next-table probe namespace: %w", err)}
	}
	defer handle.Close()

	lo, err := handle.LinkByName("lo")
	if err != nil {
		return Result{State: StateUnknown, Reason: fmt.Errorf("look up lo in the next-table probe namespace: %w", err)}
	}
	if err := handle.LinkSetUp(lo); err != nil {
		return Result{State: StateUnknown, Reason: fmt.Errorf("bring up lo in the next-table probe namespace: %w", err)}
	}

	_, dstNet, _ := net.ParseCIDR("198.51.100.0/24")
	route := &netlink.Route{
		LinkIndex: lo.Attrs().Index,
		Dst:       dstNet,
		Table:     unix.RT_TABLE_MAIN,
		Scope:     netlink.SCOPE_UNIVERSE,
		Encap:     &nextTableProbeEncap{tableID: nextTableProbeTargetID},
	}
	return classifyNextTableRouteAddError(handle.RouteAdd(route))
}

func classifyNextTableRouteAddError(err error) Result {
	if err == nil {
		return Result{State: StatePresent}
	}
	if errors.Is(err, unix.EOPNOTSUPP) {
		return nextTableAbsentResult(err)
	}
	if errors.Is(err, unix.EINVAL) {
		return nextTableAbsentResult(err)
	}
	return Result{State: StateUnknown, Reason: fmt.Errorf("install next-table probe route: %w", err)}
}

func nextTableAbsentResult(err error) Result {
	return Result{
		State:  StateAbsent,
		Reason: fmt.Errorf("the kernel refused a next-table LWTUNNEL route (no CONFIG_LWTUNNEL_NEXT_TABLE; run Ze on Ze's own kernel (-ze)): %w", err),
	}
}
